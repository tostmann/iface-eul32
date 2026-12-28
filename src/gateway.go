// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The radio module answers every request, but an answer does not say to which one: it belongs to the request under way. So
// they go out one after the other, and the others wait in the outbox.

const (
	packetResponse = 0x02
	packetEvent    = 0x04
	packetCommand  = 0x05 // see smartack.go for 0x06

	askVersion = 0x03
	askBaseID  = 0x08
	askKeys    = 0x1d // of how many devices it knows the key itself
	askAirtime = 0x23 // how much of the time on air that the law allows was used

	eventReady = 0x04 // the module has started again

	returnOK     = 0x00
	returnLocked = 0x05 // that time is used up
)

// The tests have shorter ones.
var (
	openPause     = 2 * time.Second         // before the line is opened once more
	answerTime    = 500 * time.Millisecond  // so long the module has for an answer
	answerOverNet = 1500 * time.Millisecond // a network that loses something sends it again after 0.2 s, 0.4 s and so on
	sendPause     = 50 * time.Millisecond   // the module repeats a telegram for 40 ms
	deafFor       = 150 * time.Millisecond  // after an answer to what it has asked: less than 70 ms at a TCM515, measured
	greetFor      = 5 * time.Second         // a stick may start when it is opened
	idleTime      = time.Minute             // without a request; then the module is asked something, also for gateways that end an idle connection
	notedWithin   = 500 * time.Millisecond  // see follow
)

// what goes out first
const (
	rankAnswer   = iota // to a device that wants to be paired and waits for half a second
	rankStop            // something is to stand still
	rankCommand         // the user wants something
	rankQuestion        // the addon wants to know something
)

const mostOrders = 200

// order is a telegram that waits for its turn.
type order struct {
	rank   int
	name   string // a newer order of this name takes its place; "": none does
	packet []byte
	seal   func() ([]byte, error) // makes the packet when it goes out, if it has to be made only then
	then   func(error)            // what became of it; not for one whose place was taken
	result chan error             // the same, for whoever waits for it
	until  time.Time              // so long it waits
	stop   func() bool            // ends the timer for that
	once   bool                   // it must not go out twice …
	minded bool                   // … and whoever has made it finds out whether it did, if the line broke meanwhile
	press  bool                   // a key goes down with it, which has to come up again
	over   atomic.Bool            // it is sent, or will not be
	base   uint32                 // it is no telegram, but gives the module this base ID; see swap.go
	from   uint32                 // the ID it is sent with
}

func (o *order) finish(err error) {
	if o.then != nil {
		o.then(err)
	}
	o.over.Store(true)
	if o.minded && errors.Is(err, errUnsure) {
		err = nil
	}
	o.result <- err
}

type outbox struct {
	mu     sync.Mutex
	orders []*order
	last   *order // the gateway may be sending it just now
	closed bool
	news   chan struct{}
	spoke  map[uint32]time.Time // when something went out with an ID, see double
}

// post puts an order into the outbox, where it waits so long at most.
func (h *hub) post(o *order, wait time.Duration) error {
	o.result = make(chan error, 1)
	b := &h.outbox
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errLeaves
	}
	i := slices.IndexFunc(b.orders, func(w *order) bool { return o.name != "" && w.name == o.name })
	if i >= 0 {
		b.orders[i].stop()
		b.orders[i].result <- nil
		if b.orders[i].rank == o.rank {
			b.orders[i] = o
		} else {
			b.orders, i = slices.Delete(b.orders, i, i+1), -1
		}
	}
	if i < 0 {
		if len(b.orders) >= mostOrders {
			return errors.New("too much is waiting to be sent")
		}
		if i = slices.IndexFunc(b.orders, func(w *order) bool { return w.rank > o.rank }); i < 0 {
			i = len(b.orders)
		}
		b.orders = slices.Insert(b.orders, i, o)
	}
	o.until = h.clock.Now().Add(wait)
	h.wait(o)
	b.wake()
	return nil
}

// wake has the loop that talks with the module look what there is to do.
func (b *outbox) wake() {
	select {
	case b.news <- struct{}{}:
	default:
	}
}

// wait ends an order that nobody has taken in time. With the outbox's lock.
func (h *hub) wait(o *order) {
	o.stop = h.clock.AfterFunc(max(0, o.until.Sub(h.clock.Now())), func() {
		if h.outbox.take(o) {
			o.finish(h.whyWaiting())
		}
	})
}

// again puts an order back to the front: the line broke while it was being sent, and nobody knows whether it went out.
func (h *hub) again(o *order) {
	b := &h.outbox
	b.mu.Lock()
	defer b.mu.Unlock()
	if o.name != "" && slices.ContainsFunc(b.orders, func(w *order) bool { return w.name == o.name }) { // a newer one has come
		o.result <- nil
		return
	}
	b.orders = slices.Insert(b.orders, 0, o)
	h.wait(o)
}

func (h *hub) whyWaiting() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.missing(); err != nil {
		return err
	}
	return errors.New("too much was waiting to be sent")
}

// missing says why the gateway sends nothing, nil if it does. With the hub's lock.
func (h *hub) missing() error {
	switch {
	case !h.connected:
		return errors.New(notConnected)
	case h.module.Base == 0:
		return errSilent
	}
	return nil
}

// next takes the order out that is sent now. From then on neither a newer one nor its patience can end it: it may be on the air.
func (b *outbox) next(now time.Time) *order {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.orders) == 0 {
		return nil
	}
	o := b.orders[0]
	o.stop()
	b.orders, b.last, b.spoke[o.from] = slices.Delete(b.orders, 0, 1), o, now
	return o
}

// since is how long ago something went out with this ID.
func (b *outbox) since(id uint32, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return now.Sub(b.spoke[id])
}

// presses says whether a key may be going down just now: the gateway has the telegram, and has not said yet that it is sent.
func (b *outbox) presses() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.last != nil && b.last.press && !b.last.over.Load()
}

// first is the order that is to be sent next.
func (b *outbox) first() *order {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.orders) == 0 {
		return nil
	}
	return b.orders[0]
}

// waits says whether an order is still in there.
func (b *outbox) waits(o *order) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.orders, o)
}

// take takes an order out. False: it is no longer there.
func (b *outbox) take(o *order) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.Index(b.orders, o)
	if i < 0 {
		return false
	}
	b.orders = slices.Delete(b.orders, i, i+1)
	return true
}

// close ends the waiting: whoever still waits is told so.
func (b *outbox) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.drop(true)
}

// drop ends what still waits, for the addon ends: all of it, or only what lets a key go down.
func (b *outbox) drop(all bool) {
	b.mu.Lock()
	waiting := slices.Clone(b.orders)
	b.mu.Unlock()
	for _, o := range waiting {
		if (all || o.press) && b.take(o) {
			o.stop()
			o.finish(errLeaves)
		}
	}
}

// module is what the radio module says of itself.
type module struct {
	Name string
	Chip uint32 // its own ID
	Base uint32 // the first of the 128 IDs it may send with
	Keys int    // so many devices it decrypts itself, because other software has told it to

	Changes int // so often its base ID can still be changed, endless if there is no limit, untold if it does not say
}

// has says whether this is one of the IDs the module sends with. Its own telegrams come back through repeaters.
func (m module) has(id uint32) bool { return id != 0 && (id == m.Chip || m.sends(id)) }

// label is the ID it sends with, "" if it cannot.
func (m module) label() string {
	if m.Base == 0 {
		return ""
	}
	return senderLabel(m.Base)
}

func (m module) sends(id uint32) bool { return m.Base != 0 && id >= m.Base && id < m.Base+128 }

const firstBase = 0xff800000 // a base ID is never lower, a module's own ID always

// link is the open line to the module.
type link struct {
	line     io.ReadWriter
	writing  sync.Mutex
	patience time.Duration             // for an answer
	answers  chan Packet               // those that nobody has taken yet, the oldest first
	held     atomic.Pointer[time.Time] // see read
	ended    chan struct{}             // closed when nothing comes any more
	why      error                     // valid after that
	last     time.Time                 // of the last request
	replied  time.Time                 // … and of the last answer to what the module has asked. With writing

	mu    sync.Mutex
	noted chan struct{} // while an order is under way; closed when it is noted what became of it
	taken bool          // the module has said that already
}

var (
	errSilent = errors.New("the gateway does not answer")
	errUnsure = errors.New("the gateway did not confirm it: nobody knows whether it was sent, or when")
)

// What a device answers may come at the same moment as what the module says of the telegram before it: busware's bridge for the network
// collects for 0.1 s what it has to pass on. That the telegram went out has to be noted first, or the device seems to speak by itself.
// So begin and settle stand around an order, came takes what the module answers, and whatever it says after that waits in follow.

func (l *link) begin() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.noted, l.taken = make(chan struct{}), false
}

func (l *link) settle() {
	l.mu.Lock()
	defer l.mu.Unlock()
	close(l.noted)
	l.noted = nil
}

func (l *link) came(p Packet) {
	l.mu.Lock()
	l.taken = l.taken || len(p.Data) == 1 && p.Data[0] == returnOK // only what it says of a telegram is a single byte
	l.mu.Unlock()
	select {
	case l.answers <- p:
	default: // nobody has wanted the others for long: in the network somebody else may ask the same gateway things
	}
}

func (l *link) follow(ctx context.Context) {
	l.mu.Lock()
	noted, taken := l.noted, l.taken
	l.mu.Unlock()
	if noted == nil || !taken {
		return
	}
	select {
	case <-noted:
	case <-time.After(notedWithin):
	case <-ctx.Done():
	}
}

// left is how much longer the answer to the last request may take, whatever else comes meanwhile.
func (l *link) left() time.Duration { return 3*l.patience - time.Since(l.last) }

// behind says how much longer an answer may take because it lies behind a packet that is not complete, or was only noise.
func (l *link) behind() time.Duration {
	if until := l.held.Load(); until != nil && time.Since(l.last) < l.patience+longestOverNet {
		return time.Until(*until) + lastLook
	}
	return 0
}

// pause waits until the module can take something again.
func (l *link) pause(ctx context.Context) error {
	select {
	case <-time.After(sendPause - time.Since(l.last)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// write sends a request.
func (l *link) write(packet []byte) error {
	l.writing.Lock()
	defer l.writing.Unlock()
	for wait := deafFor - time.Since(l.replied); wait > 0; wait = deafFor - time.Since(l.replied) {
		l.writing.Unlock() // it may ask something else meanwhile, and that has to be answered at once
		time.Sleep(wait)
		l.writing.Lock()
	}
	err := l.put(packet)
	l.last = time.Now()
	return err
}

// reply answers what the module has asked. For a while it hears nothing then: a telegram would be lost, and it would not even say so.
func (l *link) reply(packet []byte) {
	l.writing.Lock()
	defer l.writing.Unlock()
	l.put(packet) // if that fails, the line is broken, and the next request notices it
	l.replied = time.Now()
}

// crossed says whether the module had asked something itself when the last request came. Then it does not do that, and says it cannot.
func (l *link) crossed() bool {
	l.writing.Lock()
	defer l.writing.Unlock()
	return l.replied.After(l.last)
}

func (l *link) put(packet []byte) error {
	if d, ok := l.line.(interface{ SetWriteDeadline(time.Time) error }); ok {
		d.SetWriteDeadline(time.Now().Add(l.patience))
	}
	_, err := l.line.Write(packet)
	return err
}

// ask sends a request and waits for the answer to it. If that takes too long it is late, and nobody knows when the module did it. Only
// when there is none for much longer the next request goes out: an answer does not say to which one it belongs. The same request goes
// out once more only if the module has not done it because it was asking something itself.
func (l *link) ask(ctx context.Context, packet []byte) (a Packet, late bool, err error) {
	for {
		for len(l.answers) > 0 { // they came too late, nobody waits for them any more
			<-l.answers
		}
		if err = l.write(packet); err != nil {
			return a, false, err
		}
		if a, err = l.await(ctx, l.patience); errors.Is(err, errSilent) {
			a, err = l.await(ctx, 2*l.patience)
			late = true
		}
		if err != nil || a.Data[0] != returnUnknown || !l.crossed() {
			return a, late, err
		}
	}
}

// await waits for the next answer.
func (l *link) await(ctx context.Context, wait time.Duration) (Packet, error) {
	for ; wait > 0; wait = l.behind() {
		select {
		case a := <-l.answers:
			if len(a.Data) == 0 {
				return Packet{}, errSilent
			}
			return a, nil
		case <-l.ended:
			return Packet{}, l.why
		case <-ctx.Done():
			return Packet{}, ctx.Err()
		case <-time.After(wait):
		}
	}
	return Packet{}, errSilent
}

// query has the module do something, and tries it twice if need be: when there is no answer, and also when it cannot do that, for in the
// network somebody else may have been told so. The answer has one byte at least, the return code.
func (l *link) query(ctx context.Context, kind byte, data ...byte) (a Packet, err error) {
	packet, err := EncodePacket(kind, data, nil)
	if err != nil {
		return a, err
	}
	for range 2 {
		if err = l.pause(ctx); err != nil {
			return a, err
		}
		if a, _, err = l.ask(ctx, packet); err == nil && a.Data[0] != returnUnknown || err != nil && !errors.Is(err, errSilent) {
			break
		}
	}
	return a, err
}

// tell asks the module for something that it knows. Nothing, if it does not know the question.
func (l *link) tell(ctx context.Context, what byte) ([]byte, error) {
	a, err := l.query(ctx, packetCommand, what)
	if err != nil || a.Data[0] != returnOK {
		return nil, err
	}
	return a.Data[1:], nil
}

// learn asks for something whose answer has a length of its own. One that does not fit belongs to an earlier question, or to somebody
// else's: a stick may have asked the module itself, and what it was told lies in the line, too.
func (l *link) learn(ctx context.Context, what byte, fits func(size int) bool) (a Packet, err error) {
	a, err = l.query(ctx, packetCommand, what)
	for err == nil && a.Data[0] == returnOK && !fits(len(a.Data)) {
		a, err = l.await(ctx, l.left())
	}
	return a, err
}

// greet asks the module who it is. One that does not say its base ID cannot send.
func (l *link) greet(ctx context.Context) (m module, err error) {
	a, err := l.learn(ctx, askVersion, func(size int) bool { return size > 32 })
	if err != nil {
		return m, err
	}
	if a.Data[0] != returnOK {
		return m, errSilent
	}
	v := a.Data[1:]
	name, _, _ := strings.Cut(string(v[16:32]), "\x00")
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, name)
	m.Name = strings.TrimSpace(fmt.Sprintf("%s %d.%d.%d.%d", name, v[0], v[1], v[2], v[3]))
	m.Chip = binary.BigEndian.Uint32(v[8:])
	b, err := l.learn(ctx, askBaseID, func(size int) bool { return size == 5 })
	if err != nil || b.Data[0] != returnOK {
		return m, err
	}
	if m.Base, m.Changes = binary.BigEndian.Uint32(b.Data[1:]), untold; len(b.Optional) > 0 {
		m.Changes = int(b.Optional[0])
	}
	k, err := l.learn(ctx, askKeys, func(size int) bool { return size == 2 })
	if err == nil && k.Data[0] == returnOK {
		m.Keys = int(k.Data[1])
	}
	if errors.Is(err, errSilent) { // it has answered the others, so it does not know this one
		err = nil
	}
	return m, err
}

const (
	stateOpen   = "connected"
	stateSilent = "the line is open, but no EnOcean gateway answers"
	stateMute   = "connected, but the gateway does not answer: it can receive, but not send"
)

// converse talks with the module until the line breaks or ctx ends, and closes the line. What the module hears goes to frames.
//
// A stick may keep what it hears while nobody reads its port, and hand that on as soon as somebody does: busware's own firmware for the
// EUL32 keeps some kilobytes, the oldest first. A key pressed an hour ago must not switch anything now. All that lies there comes before the
// answer to a question that is asked now, so nothing counts until the module has said who it is, or has not answered for a while.
func (h *hub) converse(ctx context.Context, line io.ReadWriteCloser, frames chan<- Packet, status func(bool, string)) error {
	l := &link{line: line, patience: answerTime, answers: make(chan Packet, 16), ended: make(chan struct{})}
	if _, ok := line.(net.Conn); ok {
		l.patience = answerOverNet
	}
	restarted := make(chan struct{}, 1)
	var heard, greeted atomic.Bool
	var old atomic.Int32
	go func() {
		defer close(l.ended)
		l.why = read(line, &l.held, func(p Packet) {
			if !heard.Swap(true) { // nothing but a gateway speaks like this
				status(true, stateOpen)
			}
			switch {
			case p.Type == packetResponse:
				l.came(p)
			case p.Type == packetEvent && len(p.Data) > 0 && p.Data[0] == eventReady:
				select {
				case restarted <- struct{}{}:
				default:
				}
			case p.Type == packetEvent && len(p.Data) == 17 && p.Data[0] == eventApplies:
				answer, then := h.applies(p.Data)
				l.reply(answer)
				then()
			case p.Type == packetRadioERP1 && !greeted.Load():
				old.Add(1)
			case p.Type == packetRadioERP1:
				l.follow(ctx)
				select {
				case frames <- p:
				case <-ctx.Done():
				}
			}
		})
	}()
	stop := context.AfterFunc(ctx, func() { line.Close() })
	defer func() {
		stop()
		line.Close()
		<-l.ended
	}()

	hello := func(patience time.Duration) error {
		begin := time.Now()
		m, err := l.greet(ctx)
		for errors.Is(err, errSilent) && time.Since(begin) < patience {
			m, err = l.greet(ctx)
		}
		if err != nil && !errors.Is(err, errSilent) {
			return err
		}
		h.welcome(m)
		if m.Base == 0 && !heard.Load() {
			status(false, stateSilent)
		}
		if m.Base != 0 {
			status(true, stateOpen)
		} else if heard.Load() {
			status(true, stateMute)
		}
		return nil
	}
	if err := hello(greetFor); err != nil {
		return err
	}
	if greeted.Store(true); old.Load() > 0 {
		log.Printf("gateway: %d telegrams came before it had answered. They may be old, so they do not count", old.Load())
	}
	for {
		for h.outbox.first() != nil && h.canSend() {
			if err := l.pause(ctx); err != nil {
				return err
			}
			o := h.outbox.next(h.clock.Now()) // not before the pause: a newer one may have come
			if o == nil {
				continue
			}
			var err error
			if o.base != 0 {
				err = h.renumber(ctx, l, o, hello)
			} else {
				err = h.deliver(ctx, l, o)
			}
			if err != nil {
				return err
			}
		}
		if err := h.mail(ctx, l); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-l.ended:
			return l.why
		case <-h.outbox.news:
		case <-restarted:
			if err := hello(greetFor); err != nil {
				return err
			}
		case <-time.After(idleTime - time.Since(l.last)):
			if !h.canSend() {
				if err := hello(0); err != nil {
					return err
				}
			} else if err := h.airtime(ctx, l); err != nil {
				return err
			}
		}
	}
}

// deliver has the module send a telegram, and tells the order what became of it. With an error the line is broken.
func (h *hub) deliver(ctx context.Context, l *link, o *order) error {
	packet, err := o.ready()
	if err != nil {
		o.finish(err)
		return nil
	}
	l.begin()
	defer l.settle()
	e, note := h.diary.goes(o, packet, h.clock.Now())
	a, late, err := l.ask(ctx, packet)
	for err == nil && len(a.Data) > 1 { // to a question before that, or to somebody else's: the one to a telegram is a single byte
		a, err = l.await(ctx, l.left())
		late = time.Since(l.last) > l.patience
	}
	if errors.Is(err, errSilent) { // it may be on the air, so it does not go out once more just like that. If the module is there, the device will tell
		if a, err = l.query(ctx, packetCommand, askVersion); err == nil && len(a.Data) == 1 { // the one to the telegram, at last
			l.await(ctx, 3*l.patience)
		} else if err == nil {
			log.Printf("gateway: no answer to a telegram, it may be on the air")
			a = Packet{Data: []byte{returnOK}}
		}
	}
	if err != nil {
		h.diary.became(e, note+"the line broke", nil)
		if o.once {
			o.finish(errUnsure)
		} else {
			h.again(o)
		}
		return err
	}
	if err = h.judge(ctx, l, a); err == nil && late && o.once { // nobody knows when it went out, and there that counts
		err = errUnsure
	}
	if err != nil {
		h.diary.became(e, note+err.Error(), nil)
	} else {
		h.diary.became(e, note+"taken", nil)
	}
	o.finish(err)
	return nil
}

// judge reads the module's answer to a telegram it was to send.
func (h *hub) judge(ctx context.Context, l *link, a Packet) error {
	switch code := a.Data[0]; code {
	case returnOK:
		return nil
	case returnLocked:
		if err := h.airtime(ctx, l); err != nil {
			return err
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.lockedUntil = h.clock.Now().Add(max(h.air.Next, time.Second))
		return h.locked()
	default:
		return fmt.Errorf("the gateway refused to send it (code %02X)", code)
	}
}

// airtime is what the module says of its time on air within the last hour.
type airtime struct {
	Known bool
	Share int           // percent of what is allowed: used at a TCM 515, others may mean what is left
	Next  time.Duration // until some of it is free again
}

// airtime asks for it. A module may not know the question, but it answers all the same, and that is worth knowing too.
func (h *hub) airtime(ctx context.Context, l *link) error {
	v, err := l.tell(ctx, askAirtime)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.air = (airtime{}); len(v) >= 6 && len(v) < 32 { // so long is the answer to who it is, and somebody else may just have asked that
		h.air = airtime{true, int(v[0]), time.Duration(binary.BigEndian.Uint16(v[4:])) * time.Second}
	}
	return nil
}

// airUsed is what it has used in percent, -1 if it does not say, or nobody knows what it means. With the hub's lock.
func (h *hub) airUsed() int {
	if !h.air.Known || !strings.HasPrefix(h.module.Name, "TCM515") {
		return -1
	}
	return h.air.Share
}

// locked says that the time on air is used up, nil if it is not. With the hub's lock.
func (h *hub) locked() error {
	if rest := h.lockedUntil.Sub(h.clock.Now()); rest > 0 {
		return fmt.Errorf("the gateway has used up the time it may send within an hour; try again in %.0f s", rest.Seconds())
	}
	return nil
}

// welcome notes who the gateway is.
func (h *hub) welcome(m module) {
	h.mu.Lock()
	defer h.release()
	if m != h.module && m.Base != 0 {
		log.Printf("gateway: %s, sends as %s", m.Name, senderLabel(m.Base))
		if m.Keys > 0 {
			log.Printf("gateway: it has the keys of %d devices itself. What they send arrives as if they did not encrypt", m.Keys)
		}
	}
	h.module, h.boxes, h.applying, h.keeping, h.mailless = m, map[uint32]bool{}, time.Time{}, false, false
	h.curious()
}

func (h *hub) canSend() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.module.Base != 0
}
