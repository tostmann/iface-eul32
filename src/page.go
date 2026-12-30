// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/cgi"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The settings page runs as a CGI: the system starts this program as the addon's user, behind its session gate. It keeps
// nothing and writes no file, it asks the running addon over the interface's port. The gate lets every account in, so the
// page itself asks the system who may change something: the same accounts that may call eul32.* over the system's API.

var page = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">{{if .Wait}}<meta http-equiv="refresh" content="3">{{end}}<title>EnOcean</title><style>
:root{color-scheme:light dark;--line:#8884;--warn:#c33}@media(prefers-color-scheme:dark){:root{--warn:#f77}}body{font:15px/1.45 system-ui,sans-serif;margin:0 auto;max-width:46rem;padding:1rem}
h1{font-size:1.25rem;margin:0 0 .75rem}h2{font-size:1.05rem;margin:1.75rem 0 .5rem}p{margin:.5rem 0}
input,select,textarea{font:inherit;padding:.4rem .5rem;box-sizing:border-box;width:100%}button{font:inherit;padding:.4rem .9rem}
form.set{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.6fr);gap:.6rem 1rem;align-items:center}.go{grid-column:2;justify-self:start}
.unit{display:flex;gap:.5rem;align-items:center}.unit span{white-space:nowrap}
.state{border:1px solid var(--line);border-radius:6px;padding:.5rem .75rem;margin:.5rem 0}.bad{border-color:#c33}.good{border-color:#393}
.list{list-style:none;margin:.5rem 0;padding:0}.list>li{border-top:1px solid var(--line);padding:.6rem 0}.list>li:last-child{border-bottom:1px solid var(--line)}
.row{display:flex;flex-wrap:wrap;gap:.1rem 1rem;justify-content:space-between}.dim{opacity:.75}.id{font-variant-numeric:tabular-nums;white-space:nowrap}
pre{overflow-x:auto;font-size:.8rem;border:1px solid var(--line);border-radius:6px;padding:.75rem}
.values{display:flex;flex-wrap:wrap;gap:.1rem 1.1rem;margin:.15rem 0}.values b{font-weight:600}.warn{color:var(--warn)}
.add{display:grid;grid-template-columns:minmax(0,1.4fr) minmax(0,1.4fr) max-content;gap:.5rem;margin-top:.5rem;align-items:center}.add button{justify-self:start}
a{color:inherit}summary{cursor:pointer}details>*:not(summary){margin-top:.5rem}
@media(max-width:34rem){form.set,.add{grid-template-columns:minmax(0,1fr)}.go{grid-column:1}}
</style></head><body>
<h1>EnOcean devices</h1>
{{if .Fail}}<p class="state bad">{{.Fail}}</p>{{end}}
{{with .S}}{{if .connected}}<div class="state good">Connected to {{.endpoint}}{{with $.Gateway}}<br><span class="dim">{{.}}</span>{{end}}</div>{{else if .connecting}}<p class="state">Connecting to {{.endpoint}} …</p>{{else if .endpoint}}<p class="state bad">Not connected to {{.endpoint}}: {{.transport}}</p>{{else}}<p class="state bad">No gateway chosen yet</p>{{end}}{{end}}
{{with .S}}{{if .keys}}<p class="state bad">The gateway itself has the keys of {{.keys}} devices, from other software that has used it. What they send arrives here decrypted already, and that does not count for a device whose key is known here. If one of them is not heard, delete the keys in the gateway with that software.</p>{{end}}{{end}}
{{if not .May}}<p class="dim">Only an administrator can change something on this page.</p>{{end}}
{{with .Double}}<p class="state bad">{{.}}</p>{{end}}
{{if not .Pairing}}{{range .Others}}<div class="state bad"><p>{{.Says}}</p>{{if .Can}}<p>{{.Can}}</p>{{if $.May}}<form method="post" action="{{$.Self}}"><input type="hidden" name="do" value="base"><input type="hidden" name="base" value="{{.Base}}"><button>Send as {{.Base}} from now on</button></form>{{end}}{{end}}</div>{{end}}{{end}}
{{if .Report}}<h2>Report</h2>
<p>Read it before you pass it on. <a href="{{.Self}}?report=file" download>Save it as a file</a> · <a href="{{.Self}}">Back</a></p>
<pre>{{.Report}}</pre>
{{else if .What}}{{with .What}}<h2>What could {{.Sender}} be?</h2>
{{if .Rows}}<p>This is what its last telegram means in each profile. Find the one that is true; the data sheet of the device names it too.</p>
<ul class="list">{{range .Rows}}<li><div class="row"><span><strong class="id">{{.ID}}</strong> {{.Title}}</span>{{if $.May}}<form method="post" action="{{$.Self}}"><input type="hidden" name="do" value="add"><input type="hidden" name="sender" value="{{$.What.Sender}}"><input type="hidden" name="profile" value="{{.ID}}"><button aria-label="Add as {{.ID}}">Add</button></form>{{end}}</div>
<div class="values">{{range .Values}}<span>{{.Label}} <b>{{.Text}}</b></span>{{end}}</div></li>{{end}}</ul>{{else}}<p>Its last telegram has no meaning in any profile of this version, or it has sent none but its introduction.</p>{{end}}{{end}}
<p><a href="{{.Self}}">Back</a></p>
{{else if .Tried}}{{with .Tried}}<h2>A telegram to {{.Name}}</h2>
{{if .Fail}}<p class="state bad"><span class="id">{{.Telegram}}</span> did not go out: {{.Fail}}.</p>
{{else if .Waits}}<p class="state"><span class="id">{{.Telegram}}</span> goes out when the device reports next, for until then it sleeps.</p>
<p><a href="{{$.Self}}?tried=1">Look again</a></p>
{{else if not .At}}<p class="state bad"><span class="id">{{.Telegram}}</span> did not go out: the device has not reported since.</p>
{{else}}{{if .Unsure}}<p class="state bad">Nobody knows whether <span class="id">{{.Telegram}}</span> went out at {{.At}}, for the gateway did not confirm it.</p>
{{else}}<p class="state good"><span class="id">{{.Telegram}}</span> went out at {{.At}}.</p>
{{end}}<p>{{if .Over}}What was sent (&gt;) and heard (&lt;) in the {{.Seconds}} seconds after that{{else}}What was sent (&gt;) and heard (&lt;) so far, for another moment{{end}}, {{.Number}} is the device:</p>
<pre>{{range .Lines}}{{.}}
{{end}}</pre>
<p class="dim">Pass that on together with what the device has done: that stands nowhere here. The report has these telegrams, too.</p>{{end}}{{end}}
<p><a href="{{.Self}}">Back</a></p>
{{else if .S}}{{if and .May (not .Pairing) (not .S.connected)}}{{template "gateway" .}}
{{end}}{{if or .Pairing .Guests .S.connected}}<h2>Pair a device</h2>
{{if .Pairing}}<p class="state">Pairing is on for another {{.Pairing}} s. Press the teach-in key of the device now.</p>
{{if not .S.mailboxes}}<p>This gateway has no mailboxes, so devices that use Smart Acknowledge cannot be paired with it.</p>{{end}}
{{if .May}}<form method="post"><input type="hidden" name="do" value="stop"><button>Stop pairing</button></form>{{end}}
{{else if and .May .S.connected}}<form method="post"><input type="hidden" name="do" value="pair"><button>Start pairing for a minute</button></form>
<p class="dim">This is for devices that say what they are when their teach-in key is pressed: switch actuators, radiator valves and many sensors. Keys do not, look for them below. Devices that encrypt tell their key now, too; their manuals say how.</p>{{end}}
{{if .Guests}}<ul class="list">{{range .Guests}}<li><div class="row"><span><strong class="id">{{.Sender}}</strong> {{.Profile}} {{.Title}}</span><span class="dim">{{.At}}</span></div>
<p>{{.Result}}</p></li>{{end}}</ul>{{end}}{{end}}
{{if .Pairing}}<p class="dim">The devices and the settings are back on this page when pairing is over.</p>{{else if .Begun}}<h2>Devices</h2>
{{if .Devices}}<ul class="list">{{range .Devices}}{{$d := .}}<li><div class="row"><strong>{{.Name}}</strong>{{if .Unreachable}}<span class="warn">unreachable</span>{{end}}</div>
<div class="values">{{range .Values}}<span{{if .Bad}} class="warn"{{end}}>{{.Label}} <b>{{.Text}}</b></span>{{end}}</div>
{{if .Why}}<p class="warn">This version cannot use it: {{.Why}}. It is kept as it is until you remove it.</p>{{end}}{{with .Advice}}<p>{{.}}</p>{{end}}{{if .Kept}}<p class="dim">Read before the addon or the gateway was away{{if ne .Kept .Heard}}, {{.Kept}}{{end}}. openccu-lite gets the value again with the next telegram.</p>{{end}}
<div class="row dim"><span><span class="id">{{.Sender}} · {{.Profile}}</span> {{.Title}}{{with .Number}}{{if .Changed}}, still called <span class="id">{{$d.Address}}</span> in openccu-lite{{end}}{{end}}</span>{{if not .Why}}<span>{{if .Heard}}last telegram {{.Heard}}{{else}}not heard yet{{end}}</span>{{end}}</div>
{{if $.May}}{{if .Names}}<details{{if .Plain}} open{{end}}><summary>Name</summary><form class="set" method="post"><input type="hidden" name="do" value="rename"><input type="hidden" name="address" value="{{.Address}}">
{{range .Names}}{{if not .Follows}}<label for="{{$d.Address}}.n{{.Channel}}">{{.Label}}</label><input id="{{$d.Address}}.n{{.Channel}}" name="name.{{.Channel}}" value="{{.Text}}" maxlength="90"{{if lt .Channel 0}} required{{end}}>{{end}}<input type="hidden" name="was.{{.Channel}}" value="{{.Text}}">
{{end}}<button class="go">Save</button></form>{{if .Several}}<p class="dim">A channel that is called after the device follows it when that gets another name. Empty its field to have it called like that again.</p>{{end}}</details>{{end}}
{{range .Groups}}<details><summary>{{if .Stored}}Settings in the device{{else}}Settings{{end}}</summary>{{if .Stored}}<p class="dim">They stand in the device itself. {{if .Blank}}It does not tell them: what is empty here is not known, and stays as it is.{{else}}{{if .Unknown}}It does not tell them, and none were saved here yet: below is what is usual, not what holds now. {{end}}Saving sends all of a group, also what you did not change.{{end}}</p>{{end}}
<form class="set" method="post"><input type="hidden" name="do" value="set"><input type="hidden" name="address" value="{{$d.Address}}">
{{range .Rows}}<label for="{{$d.Address}}.{{.Name}}">{{.Label}}</label>{{if .Options}}<select id="{{$d.Address}}.{{.Name}}" name="{{.Name}}">{{range .Options}}<option value="{{.Value}}"{{if .Chosen}} selected{{end}}>{{.Text}}</option>{{end}}</select>
{{else}}<span class="unit"><input id="{{$d.Address}}.{{.Name}}" name="{{.Name}}" type="number" min="{{.Min}}" max="{{.Max}}" step="{{.Step}}" value="{{.Value}}"{{if not .Blank}} required{{end}}><span class="dim">{{.Unit}}{{if .Unit}}, {{end}}usually {{.Usual}}</span></span>{{end}}
{{end}}<button class="go">{{if .Stored}}Save in the device{{else}}Save{{end}}</button></form>{{if and $d.Patience (not .Stored)}}<p class="dim">As it is now, it counts as unreachable after {{$d.Patience}} without a telegram. {{if $d.Asked}}The addon asks it from time to time, that is what “automatic” relies on.{{else}}“Automatic” learns how often the device reports.{{end}}</p>{{end}}</details>{{end}}
{{if .Rooms}}<details><summary>Thermometer</summary><form class="set" method="post"><input type="hidden" name="do" value="room"><input type="hidden" name="address" value="{{.Address}}">
<label for="{{.Address}}.r">The temperature of the room comes from</label><select id="{{.Address}}.r" name="room">{{range .Rooms}}<option value="{{.Value}}"{{if .Chosen}} selected{{end}}>{{.Text}}</option>{{end}}</select><button class="go">Save</button></form>
<p class="dim">A program can also write ROOM_TEMPERATURE; what is chosen here goes before that.</p></details>{{end}}
{{if or .Teach .Obeys}}<details><summary>{{if .Imitates}}What obeys it{{else}}Whom it obeys{{end}}</summary>{{if .Obeys}}<p>{{if .Imitates}}What has learned <span class="id">{{.Obeys}}</span> obeys it{{else}}What goes to it is sent with the ID <span class="id">{{.Obeys}}</span>{{end}}{{if .Foreign}}: that is another gateway's{{else}}: that is the gateway's ID plus {{.Offset}}{{end}}.{{with .Knows}} {{.}}.{{end}}</p>{{end}}
{{if .Teach}}<form method="post"><input type="hidden" name="do" value="teach"><input type="hidden" name="address" value="{{.Address}}"><button>Send the teach-in telegram</button></form>
<p class="dim">First set the device to learn, as its manual says. One telegram goes out with each click. Some devices forget the gateway if they learn it a second time.</p>{{end}}
{{if .Learn}}<form method="post"><input type="hidden" name="do" value="learn"><input type="hidden" name="address" value="{{.Address}}"><button>Let it learn more senders</button></form>
<p class="dim">Devices of the 62 series close their learn mode by themselves. This opens it again.</p>{{end}}
{{if .Obeys}}<form class="set" method="post"><input type="hidden" name="do" value="offset"><input type="hidden" name="address" value="{{.Address}}">
<label for="{{.Address}}.o">{{if .Imitates}}The device{{else}}It{{end}} has learned the gateway's ID plus</label><input id="{{.Address}}.o" name="offset" type="number" min="0" max="127" step="1" value="{{.Offset}}" required><button class="go">Save</button></form>
<p class="dim">Change this only if the device has learned another ID of this gateway before, for example with other software.</p>{{end}}</details>{{end}}
{{if or .Secured .CanEncrypt}}<details><summary>Encryption</summary>{{with .Secured}}{{if .Known}}<p>It encrypts what it sends{{with .Since}}, and its key is known since {{.}}{{end}}. Whatever else comes under its number does not count.</p>{{end}}
{{if .Told}}<form method="post"><input type="hidden" name="do" value="key"><input type="hidden" name="sender" value="{{$d.Sender}}"><input type="hidden" name="key" value="use"><button>{{if .Ahead}}Let the new counter count{{else}}Let the new key count{{end}}</button></form>{{end}}
{{if .Known}}<form method="post"><input type="hidden" name="do" value="key"><input type="hidden" name="sender" value="{{$d.Sender}}"><input type="hidden" name="key" value="forget"><button>Forget its key</button></form>
<p class="dim">Then it is heard again if it does not encrypt.</p>{{else}}{{template "key" $d.Sender}}{{end}}{{end}}
{{if .Encrypted}}<p>What {{if .Imitates}}it sends{{else}}goes to it{{end}} is encrypted since {{.Encrypted}}.</p>
<form method="post"><input type="hidden" name="do" value="encrypt"><input type="hidden" name="address" value="{{.Address}}"><button>Tell it the key once more</button></form>
<p class="dim">For a device that does not obey any more, because it had no power for a while, or because a backup was restored here. First set it to learn an encrypted sensor.</p>
<form method="post"><input type="hidden" name="do" value="clear"><input type="hidden" name="address" value="{{.Address}}"><button>Do not encrypt any more</button></form>
<p class="dim">First delete the encrypted sensor in the device, as its manual says. Eltako's want to hear the key once more for that.</p>
{{else if .CanEncrypt}}<p>What {{if .Imitates}}it sends{{else}}goes to it{{end}} is not encrypted: whoever records it can send it once more. Whether a device that has learned a key still obeys telegrams without one is up to the device.</p>
<form method="post"><input type="hidden" name="do" value="encrypt"><input type="hidden" name="address" value="{{.Address}}"><button>Encrypt it, and tell the key</button></form>
<p class="dim">Only for devices that learn encrypted sensors, such as Eltako's FAM14 and the actuators of the series 61, 62 and 71 that bear the sign for it. First set the device to learn an encrypted sensor, as its manual says, then click: its light goes out when it has the key. Then let it learn the gateway as before{{if .Teach}}, with the teach-in telegram{{else}}, by pressing the key{{end}}; behind a FAM14 that is not needed once more. The key itself goes out in clear, this one time.{{if .Teach}} Eltako describes it for rocker switches: if this device does not obey, use VIRTUAL-SWITCH or VIRTUAL-KEYS for it, they send like one.{{end}}</p>{{end}}</details>{{end}}
{{if .Try}}<details><summary>Try a telegram</summary><form class="set" method="post"><input type="hidden" name="do" value="try"><input type="hidden" name="address" value="{{.Address}}">
<label for="{{.Address}}.v">Telegram</label><input id="{{.Address}}.v" name="telegram" maxlength="60" required spellcheck="false" autocomplete="off" autocapitalize="characters" placeholder="A5 01 00 00 09"><button class="go">Send it to {{.Name}}</button></form>
<p class="dim">This is for finding a fault, when somebody who knows such devices has named a telegram to you. The device does what it says, so take care with blinds, gates and valves. After that you see here what the device has answered.</p></details>{{end}}
{{with .Number}}<details{{if .Echo}} open{{end}}><summary>{{if .None}}Its ID{{else}}Exchange{{end}}</summary>
{{if .None}}<p>It was added without its ID, so nobody can hear what it reports. If it does report something, choose its ID here; operate it at the device to see it among those heard below.</p>
{{range .Echo}}<form method="post"><input type="hidden" name="do" value="replace"><input type="hidden" name="address" value="{{$d.Address}}"><input type="hidden" name="by" value="{{.}}"><button>It is {{.}}, which seems to have answered</button></form>{{end}}
{{else}}<p>If this device broke, another one of the same kind can take its place. It gets the address, the name and the settings, and what openccu-lite does with it goes on. {{if .Paired}}Pair the new one first, like any other device; it{{else}}If the new one was added here already, it{{end}} disappears as a device of its own then.</p>{{end}}
<form class="set" method="post"><input type="hidden" name="do" value="replace"><input type="hidden" name="address" value="{{$d.Address}}">
<label for="{{$d.Address}}.x">{{if .None}}Its ID{{else}}The new one is{{end}}</label><input id="{{$d.Address}}.x" name="by" list="{{$d.Address}}.y" required spellcheck="false" autocomplete="off" autocapitalize="characters" placeholder="01:02:03:04">
<datalist id="{{$d.Address}}.y">{{range .Others}}<option value="{{.Value}}">{{.Text}}</option>{{end}}</datalist>
<button class="go">{{if .None}}Save{{else}}Let it take the place of {{$d.Name}}{{end}}</button></form></details>{{end}}
<details><summary>Remove</summary><form method="post"><input type="hidden" name="do" value="remove"><input type="hidden" name="sender" value="{{.Address}}">
<button>Remove {{.Name}} ({{.Sender}})</button></form></details>{{end}}</li>{{end}}</ul>
<p class="dim">{{if .Unsaid}}openccu-lite does not tell the names at the moment, these are the last ones given here.{{else}}The names are those in openccu-lite.{{end}} Keys show nothing here, they only send events.</p>
{{else}}<p>None yet.</p>{{end}}{{end}}
{{if .Begun}}<h2>Heard, not added yet</h2>
{{if .Strangers}}<ul class="list">{{range .Strangers}}<li><div class="row"><span class="id"><strong>{{.Sender}}</strong>{{if .Strength}} <span class="dim">{{.Strength}}</span>{{end}}</span><span class="dim">{{.Heard}}</span></div>
{{if .Says}}<p>{{.Says}}</p>{{end}}{{if and .Locked $.May (not $.Pairing)}}{{template "key" .Sender}}{{end}}{{if and .Offer (not $.Pairing)}}{{if $.May}}<form class="add" method="post"><input type="hidden" name="do" value="add"><input type="hidden" name="sender" value="{{.Sender}}">
<input name="profile" value="{{.Profile}}" list="profiles" required spellcheck="false" autocapitalize="characters" placeholder="Profile, like A5-04-01" aria-label="Profile of {{.Sender}}">
<input name="name" placeholder="Name" maxlength="60" aria-label="Name of {{.Sender}}"><button>Add</button></form>{{end}}<p class="dim"><a href="{{$.Self}}?what={{.Sender}}">What could it be?</a></p>{{end}}</li>{{end}}</ul>
{{else}}<p>Nobody else since the addon was started.</p>{{end}}
<p class="dim">Press a key of the device, or let it send its teach-in telegram{{if not .Pairing}}, then <a href="{{.Self}}">reload this page</a>{{end}}. The stronger the signal, the closer the device: −50 dBm is in the room, −90 dBm is far. Devices of the neighbours can show up here too.</p>
{{if and .May (not .Pairing)}}<datalist id="profiles">{{range .Profiles}}<option value="{{.ID}}">{{.Label}}</option>{{end}}</datalist>
<details><summary>Add a device by its sender ID, or without one</summary><form class="set" method="post"><input type="hidden" name="do" value="add">
<label for="s">Sender ID</label><input id="s" name="sender" spellcheck="false" autocapitalize="characters" placeholder="01:02:03:04">
<label for="t">Profile</label><input id="t" name="profile" list="profiles" required spellcheck="false" autocapitalize="characters" placeholder="A5-04-01">
<label for="n">Name</label><input id="n" name="name" maxlength="60"><button class="go">Add</button></form>
<p class="dim">Leave the sender ID empty for what never sends anything: ELTAKO-… without a report, and VIRTUAL-….</p></details>{{end}}
{{if and .May .S.connected (not .Pairing)}}{{template "gateway" .}}{{end}}{{end}}
{{if and .May (not .Pairing)}}<h2 id="help">If something does not work</h2>
<p>The report helps to find out why: how the gateway and the devices are, what was ordered, heard and sent of late, and the end of the log. So it shows what your devices did and when. IDs and names are numbers in it, and keys are left out.</p>
<p><a href="{{.Self}}?report=page">Show the report</a> · <a href="{{.Self}}?report=file" download>Save it as a file</a></p>
{{with .Posted}}{{if .Busy}}<p class="state">The report is being sent …</p>{{else if .Fail}}<p class="state bad">The report was not sent: {{.Fail}}. {{if .Next}}The addon tries it again at {{.Next}}.{{else}}Try it again later, or save it as a file and attach it to an <a href="https://github.com/tostmann/iface-eul32/issues" target="_blank" rel="noopener noreferrer">issue</a>.{{end}}</p>{{end}}
{{if .Number}}<p class="state{{if not (or .Busy .Fail)}} good{{end}}">The {{if or .Busy .Fail}}one before that{{else}}last report{{end}} was sent at {{.At}}. Its number is <strong class="id">{{.Number}}</strong>: name it when you write about it, for example in an <a href="https://github.com/tostmann/iface-eul32/issues" target="_blank" rel="noopener noreferrer">issue</a>.</p>{{end}}
<form class="set" method="post"><input type="hidden" name="do" value="send">
<label for="w">What is wrong</label><textarea id="w" name="what" rows="3" maxlength="2000" placeholder="What you have done, and what happened"></textarea>
{{if $.Devices}}<label for="b">With which device</label><select id="b" name="address"><option value="">None in particular</option>{{range $.Devices}}<option value="{{.Address}}">{{.Name}}</option>{{end}}</select>
{{end}}<label for="d">Its maker and model</label><input id="d" name="model" maxlength="200">
<label for="c">Whom to answer</label><input id="c" name="contact" maxlength="200" value="{{.Contact}}" autocomplete="off" placeholder="A mail address, or your name in a forum">
<button class="go"{{if .Busy}} disabled{{end}}>Send the report to busware.de</button></form>
<p class="dim">busware.de makes this addon. The report goes there over an encrypted connection, together with what you enter here. It is used to find the fault. The report itself is deleted after {{$.Kept}} days; our notes on the fault may quote from it. All fields may stay empty.</p>
<details{{if .Itself}} open{{end}}><summary>Send it by itself</summary>
{{if .Itself}}<p>This is on{{with .Contact}}, and the report says whom to answer: {{.}}{{end}}.</p>
<form method="post"><input type="hidden" name="do" value="reports"><input type="hidden" name="on" value="no"><button>Switch that off</button></form>
{{else}}<p>This is off.</p>
<form class="set" method="post"><input type="hidden" name="do" value="reports"><input type="hidden" name="on" value="yes">
<label for="a">Whom to answer</label><input id="a" name="contact" maxlength="200" autocomplete="off" placeholder="May stay empty"><button class="go">Switch that on</button></form>{{end}}
<p class="dim">While it is on, the same report goes to busware.de when a device does not do what it was told, when one cannot be paired, and when the addon has crashed: a few minutes later, and once a day at most. It does not go out for the same device again until that has worked once more.</p></details>{{end}}{{end}}
<p class="dim">Version {{.S.version}}</p>{{end}}
</body></html>{{define "key"}}<form class="add" method="post"><input type="hidden" name="do" value="key"><input type="hidden" name="sender" value="{{.}}">
<input name="key" required spellcheck="false" autocomplete="off" autocapitalize="characters" placeholder="Key on its label, 32 digits" aria-label="Key of {{.}}"><button>Save</button></form>{{end}}{{define "gateway"}}<h2>Gateway</h2>
<form class="set" method="post"><input type="hidden" name="do" value="save">
<label for="e">Serial port or TCP address</label><input id="e" name="endpoint" value="{{.Endpoint}}" list="ports" required spellcheck="false" autocapitalize="none" placeholder="/dev/serial/by-id/… or tcp://192.168.1.20:2329">
<datalist id="ports">{{range .Ports}}<option value="{{.}}">{{end}}</datalist>
<button class="go">Save and connect</button></form>
<p class="dim">It works with gateways that speak ESP3: an EUL32, a USB 300, PioTek's FAM-USB 515 and multigateway (MGW), or another one with a TCM 310 or TCM 515. On USB it is a serial port here. In the network it has an address and a port: 2329 at an EUL32, 5100 at PioTek's unless somebody has changed it. Tested with: EUL32.</p>
<p class="dim">A serial port must belong to this addon alone. The addon opens no other one than you enter here.</p>
<p class="dim">A new EUL32 comes without firmware. <a href="https://install.busware.de/EUL/" target="_blank" rel="noopener noreferrer">install.busware.de/EUL</a> has two for it: with “USB-serial emulation” it is a serial port here, with “EnOcean ↔ TCP Bridge” it is in the network, at tcp://… and port 2329.</p>
{{with .Native}}<details><summary>The ID it had before</summary><p>This gateway sends as {{$.S.base}}, the ID of another one. Before that it was {{.}}.</p>
<form method="post"><input type="hidden" name="do" value="base"><input type="hidden" name="base" value="{{.}}"><button>Send as {{.}} again</button></form>
<p class="dim">Only if the other gateway is to be used again: what has learned {{$.S.base}} does not obey this one any more then.</p></details>{{end}}{{end}}`))

type choice struct{ ID, Label string }

func profileChoices() []choice {
	out := []choice{}
	for _, id := range slices.Sorted(maps.Keys(profileLines)) {
		p := findProfile(id)
		label := p.Title
		if p.Note != "" {
			label += " (" + p.Note + ")"
		}
		out = append(out, choice{id, label})
	}
	return out
}

type shownValue struct {
	Label, Text string
	Bad         bool
}

type option struct {
	Value, Text string
	Chosen      bool
}

type settingRow struct {
	Name, Label, Unit, Min, Max, Step, Value, Usual string
	Options                                         []option
	Blank                                           bool // nobody knows it, and it may stay so
}

// settingGroup is the addon's own settings of a device, or those that stand in the device.
type settingGroup struct {
	Stored, Unknown, Blank bool
	Rows                   []settingRow
}

type deviceRow struct {
	Name, Address, Sender, Profile, Title, Kept, Heard, Patience, Why, Advice, Obeys string
	Knows                                                                            string // why it should obey that
	Encrypted                                                                        string // since then
	Unreachable, Asked, Teach, Learn, CanEncrypt, Try                                bool
	Foreign                                                                          bool // it obeys another gateway
	Imitates                                                                         bool // it is itself a rocker switch, and others obey it
	Offset                                                                           int
	Values                                                                           []shownValue
	Groups                                                                           []settingGroup
	Rooms                                                                            []option // the thermometers a valve can go by
	Secured                                                                          *securedRow
	Number                                                                           *numberRow
	Names                                                                            []nameRow // empty if nobody knows them
	Plain                                                                            bool      // nobody has given it a name yet
}

// nameRow is a field for the name of a channel, or with -1 for that of the device.
type nameRow struct {
	Channel     int
	Label, Text string
	Follows     bool // it is the only channel and called like the device: one field does for both
}

// Several says that the channels have fields of their own.
func (d deviceRow) Several() bool {
	return slices.ContainsFunc(d.Names, func(n nameRow) bool { return n.Channel > 0 && !n.Follows })
}

// nameRows are the fields for the names of a device, as openccu-lite has them now.
func nameRows(m M, now map[string]string) []nameRow {
	address, name := text(m, "address"), text(m, "name")
	device, channels := cmp.Or(now[address], name), structs(m["channels"])
	out := []nameRow{{Channel: -1, Label: "Name", Text: device}}
	for i, c := range channels {
		label := fmt.Sprintf("Channel %d, %s", i+1, strings.ToLower(strings.ReplaceAll(text(c, "type"), "_", " ")))
		row := nameRow{Channel: i + 1, Label: strings.TrimSpace(label + " " + text(c, "sign")), Text: cmp.Or(now[fmt.Sprintf("%s:%d", address, i+1)], name+text(c, "ending"))}
		row.Follows = len(channels) == 1 && after(row.Text, text(c, "ending"), device, name)
		out = append(out, row)
	}
	return out
}

// after says whether a channel is still called after the device: like now, or like the addon has called it first.
func after(channel, ending string, device ...string) bool {
	return slices.ContainsFunc(device, func(name string) bool { return channel == name+ending })
}

// renamed is what a form for names has changed. A channel that is called after the device follows it, also when that was renamed
// elsewhere and nobody has changed anything here. What the form does not speak of stays, and so does what somebody has changed
// elsewhere since the page was shown.
func renamed(form url.Values, m M) M {
	out, was := M{}, form.Get("was.-1")
	device := was
	if name := form.Get("name.-1"); name != was {
		device = strings.TrimSpace(name)
		out["-1"] = device
	}
	for i, c := range structs(m["channels"]) {
		ch, ending := strconv.Itoa(i+1), text(c, "ending")
		if !form.Has("was." + ch) {
			continue
		}
		old := form.Get("was." + ch)
		name := old
		if form.Has("name." + ch) {
			name = strings.TrimSpace(form.Get("name." + ch))
		}
		if name == "" || name == old && after(old, ending, was, text(m, "name")) {
			name = device + ending
		}
		if name != old {
			out[ch] = name
		}
	}
	return out
}

// numberRow is about the ID a device sends under: nil if nothing is ever heard from such a one.
type numberRow struct {
	None, Changed, Paired bool
	Former                string
	Echo                  []string
	Others                []option // who could take its place, or be it
}

// securedRow is what the page says of a device that encrypts.
type securedRow struct {
	Known, Told bool
	Ahead       bool // it is the same key, and only its counter is new
	Since       string
}

type strangerRow struct {
	Sender, Profile, Says, Heard, Strength string
	Offer                                  bool
	Locked                                 bool // it encrypts, and nobody knows its key
}

// when writes a time for people everywhere. A clock that was never set is not worth showing.
func when(v any) string {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	if t.Year() < 2024 {
		return "at an unknown time"
	}
	return t.Format("2006-01-02 15:04:05")
}

func text(m M, key string) string { s, _ := m[key].(string); return s }

func structs(v any) (out []M) {
	list, _ := v.(A)
	for _, e := range list {
		if m, ok := e.(M); ok {
			out = append(out, m)
		}
	}
	return out
}

func wordList(v any) (out []string) {
	list, _ := v.(A)
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}

// deviceRows shows the devices, under the names that openccu-lite has for them now; nil: it does not tell them.
func deviceRows(v any, now map[string]string) []deviceRow {
	out := []deviceRow{}
	for _, m := range structs(v) {
		row := deviceRow{Name: cmp.Or(now[text(m, "address")], text(m, "name")), Address: text(m, "address"), Sender: text(m, "sender"), Profile: text(m, "profile"),
			Title: text(m, "title"), Heard: when(m["heard"]), Patience: text(m, "patience"), Why: text(m, "why"), Advice: text(m, "advice"),
			Unreachable: m["unreachable"] == true, Asked: m["asked"] == true, Teach: m["teach"] == true, Learn: m["learn"] == true, Obeys: text(m, "obeys"),
			Try: m["try"] == true, Foreign: m["foreign"] == true, Knows: capital(text(m, "knows")),
			Imitates: strings.HasPrefix(text(m, "profile"), "VIRTUAL-")}
		if rooms := structs(m["rooms"]); len(rooms) > 0 || text(m, "room") != "" {
			own := "none"
			if m["measures"] == true {
				own = "the valve itself"
			}
			row.Rooms = []option{{"", own, text(m, "room") == ""}}
			for _, r := range rooms {
				row.Rooms = append(row.Rooms, option{text(r, "address"), cmp.Or(now[text(r, "address")], text(r, "name")), text(r, "address") == text(m, "room")})
			}
		}
		if s, ok := m["secured"].(M); ok {
			row.Secured = &securedRow{Known: s["known"] == true, Told: s["told"] == true, Ahead: s["ahead"] == true, Since: when(s["since"])}
		}
		if n, ok := m["number"].(M); ok && n["says"] == true {
			row.Number = &numberRow{None: n["none"] == true, Changed: n["changed"] == true, Paired: n["paired"] == true, Former: text(n, "former"), Echo: wordList(n["echo"])}
		}
		row.CanEncrypt, row.Encrypted = m["can_encrypt"] == true, when(m["encrypted"])
		if as, err := parseSender(row.Obeys); err == nil {
			row.Offset = int(as % allOffsets)
		}
		for _, r := range structs(m["values"]) {
			fault := r["channel"] == 0 && r["key"] != "RSSI_DEVICE" && r["unit"] == ""
			fine := fault || r["key"] == "WORKING" || r["key"] == "DIRECTION" // … if there is nothing
			if text(r, "text") == "" || strings.HasSuffix(text(r, "key"), "UNREACH") || fine && (r["value"] == false || r["value"] == 0) {
				continue // what is in order needs no words
			}
			if r["kept"] == true {
				row.Kept = when(r["at"])
			}
			row.Values = append(row.Values, shownValue{text(r, "label"), text(r, "text"), fault})
		}
		settings, count := structs(m["settings"]), map[string]int{}
		own, stored := settingGroup{}, settingGroup{Stored: true}
		for _, s := range settings {
			count[text(s, "key")]++
		}
		for _, s := range settings {
			f := settingRow{Name: fmt.Sprintf("%v.%s", s["channel"], text(s, "key")), Label: text(s, "label"), Unit: text(s, "unit"), Usual: text(s, "usual"),
				Min: fmt.Sprint(s["min"]), Max: fmt.Sprint(s["max"]), Value: fmt.Sprint(s["value"]), Step: "1"}
			if s["type"] == "FLOAT" {
				f.Step = "any"
			}
			if count[text(s, "key")] > 1 {
				f.Label = fmt.Sprintf("Channel %v: %s", s["channel"], f.Label)
			}
			words := wordList(s["words"])
			if f.Blank = s["keeps"] == true && s["known"] != true; f.Blank {
				if f.Value = ""; len(words) > 0 {
					f.Options = append(f.Options, option{"", "", true})
				}
			}
			for i, w := range words {
				o := option{fmt.Sprint(i), strings.ToLower(strings.ReplaceAll(w, "_", " ")), s["value"] == i && !f.Blank}
				if s["type"] == "BOOL" {
					o.Value, o.Chosen = fmt.Sprint(i == 1), s["value"] == (i == 1)
				}
				f.Options = append(f.Options, o)
			}
			if s["in_device"] == true {
				stored.Rows, stored.Unknown, stored.Blank = append(stored.Rows, f), stored.Unknown || s["known"] != true, stored.Blank || s["keeps"] == true
			} else {
				own.Rows = append(own.Rows, f)
			}
		}
		for _, g := range []settingGroup{own, stored} {
			if len(g.Rows) > 0 {
				row.Groups = append(row.Groups, g)
			}
		}
		if now != nil && row.Why == "" {
			row.Names, row.Plain = nameRows(m, now), m["plain"] == true && row.Name == text(m, "name")
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b deviceRow) int { // those that cannot be used stay at the end
		return cmp.Or(cmp.Compare(min(1, len(a.Why)), min(1, len(b.Why))), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out
}

// exchanges adds to each device who could do its work: others of the same kind, and strangers if nothing has to be paired.
func exchanges(devices []deviceRow, strangers []strangerRow) {
	at := func(heard string) string {
		if heard == "" {
			return ", not heard yet"
		}
		return ", heard " + heard
	}
	for i := range devices {
		d := &devices[i]
		if d.Number == nil {
			continue
		}
		if d.Number.Changed {
			d.Number.Others = append(d.Number.Others, option{Value: d.Number.Former, Text: "the one it was before"})
		}
		for _, o := range devices {
			if o.Address != d.Address && o.Profile == d.Profile && o.Why == "" && !d.Number.None {
				d.Number.Others = append(d.Number.Others, option{Value: o.Address, Text: o.Name + at(o.Heard)})
			}
		}
		for _, s := range strangers {
			if s.Sender != d.Number.Former && !d.Number.Paired && (s.Profile == d.Profile || s.Profile == "" || d.Number.None) {
				d.Number.Others = append(d.Number.Others, option{Value: s.Sender, Text: "no device yet" + at(s.Heard)})
			}
		}
	}
}

func strangerRows(v any, now map[string]string) []strangerRow {
	out := []strangerRow{}
	for _, m := range structs(v) {
		row := strangerRow{Sender: text(m, "sender"), Profile: text(m, "profile"), Heard: when(m["last_seen"]), Offer: true}
		if dbm, _ := m["dbm"].(int); dbm != 0 {
			row.Strength = fmt.Sprintf("%d dBm", dbm)
		}
		maker := ""
		if n, _ := m["maker"].(int); n >= 0 && m["teach"] == true {
			maker = fmt.Sprintf(", maker %03X", n)
		}
		secured, _ := m["secured"].(M)
		known := secured["known"] == true
		switch rorg, _ := m["rorg"].(int); {
		case known && rorg >= rorgSecure && rorg <= rorgSecretTI:
			row.Says = "It encrypts what it sends, and its key is known, but not yet what it is. Let it send something, or enter its profile."
		case rorg == rorgSecretTI:
			row.Says, row.Offer = "It has told its key. That counts only while pairing is on: start pairing, then let it do so once more.", false
		case rorg >= rorgSecure && rorg < rorgSecretTI:
			row.Says, row.Offer, row.Locked = "It encrypts what it sends. Start pairing, then let it tell its key; its manual says how. If there is a key on its label, you can enter that here instead; it works only if the device sends its counter along, and a rocker switch may not.", false, true
		case row.Profile != "" && findProfile(row.Profile) == nil:
			row.Says, row.Offer = fmt.Sprintf("It introduced itself as %s%s: %s.", row.Profile, maker, whyNot(row.Profile)), false
		case m["teach"] == true && row.Profile != "":
			row.Says = fmt.Sprintf("It introduced itself as %s%s: %s.", row.Profile, maker, findProfile(row.Profile).Title)
		case m["teach"] == true:
			row.Says = "It introduced itself in the old way, without saying what it is."
		case row.Profile != "":
			row.Says = fmt.Sprintf("Its telegrams look like %s: %s.", row.Profile, findProfile(row.Profile).Title)
		}
		if m["acts"] == true {
			row.Says = strings.TrimSpace(row.Says + " Eltako's actuators send the same when they have done something; for one of them choose ELTAKO-…")
		}
		if n, _ := m["count"].(int); n == 1 && m["teach"] != true && !known {
			row.Says = strings.TrimSpace(row.Says + " Heard only once so far: if it stays like that, it may have been a damaged telegram.")
		}
		if was := text(m, "was"); was != "" {
			row.Says, row.Offer, row.Locked = cmp.Or(now[text(m, "address")], was)+" had this ID before it was exchanged, and is still called so in openccu-lite. Remove it there first if this is to be a device of its own.", false, false
		}
		if known && !strings.HasPrefix(row.Says, "It encrypts") {
			row.Says = strings.TrimSpace(row.Says + " It encrypts what it sends, and its key is known.")
		}
		out = append(out, row)
	}
	return out
}

// postedRow is what has become of the last report that was to go to the makers of the addon.
type postedRow struct {
	Busy, Itself                    bool
	Number, At, Fail, Next, Contact string
}

func postedOf(s M) *postedRow {
	m, ok := s["report"].(M)
	if !ok {
		return nil
	}
	return &postedRow{Busy: m["busy"] == true, Itself: m["by_itself"] == true, Number: text(m, "number"), At: when(m["at"]), Fail: text(m, "fail"), Next: when(m["next"]), Contact: text(m, "contact")}
}

// triedRow is the last telegram somebody has tried, and what was heard after it.
type triedRow struct {
	Name, Telegram, Fail, At, Number string
	Unsure, Waits, Over              bool
	Seconds                          any
	Lines                            []string
}

func triedOf(v any, now map[string]string) *triedRow {
	m, _ := v.(M)
	if text(m, "telegram") == "" {
		return nil
	}
	return &triedRow{Name: cmp.Or(now[text(m, "address")], text(m, "name")), Telegram: text(m, "telegram"), Fail: text(m, "fail"), At: when(m["at"]), Number: text(m, "number"),
		Unsure: m["unsure"] == true, Waits: m["waits"] == true, Over: m["over"] == true, Seconds: m["seconds"], Lines: wordList(m["lines"])}
}

// capital makes a sentence of it.
func capital(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

type guestRow struct{ Sender, Profile, Title, Result, At string }

func guestRows(v any) (out []guestRow) {
	for _, m := range structs(v) {
		s := capital(text(m, "result"))
		if s != "" {
			s += "."
		}
		out = append(out, guestRow{text(m, "sender"), text(m, "profile"), text(m, "title"), s, when(m["at"])})
	}
	return out
}

// aboutGateway is what the radio module says of itself.
func aboutGateway(s M) string {
	parts := []string{}
	if name := text(s, "module"); name != "" {
		parts = append(parts, name)
	}
	if base := text(s, "base"); base != "" {
		parts = append(parts, "sends as "+base)
	}
	if used, ok := s["airtime"].(int); ok && used >= 0 {
		parts = append(parts, fmt.Sprintf("%d %% of the time it may send within an hour is used", used))
	}
	return strings.Join(parts, " · ")
}

// doubleGateway says that another one sends as this one does, "" if none does.
func doubleGateway(s M) string {
	m, _ := s["double"].(M)
	if text(m, "sender") == "" {
		return ""
	}
	return fmt.Sprintf("Another gateway sends as this one does: at %s something came from %s that did not go out here. The devices obey both. If this gateway has replaced another one, switch that one off, for good.", when(m["heard"]), text(m, "sender"))
}

// otherRow is another gateway that devices here obey, and how this one can stand in for it.
type otherRow struct{ Base, Says, Can string }

func otherRows(s M) (out []otherRow) {
	swap, _ := s["swap"].(M)
	mine, _ := swap["followers"].(int)
	changes, _ := swap["changes"].(int)
	many := func(n int, one, more string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, more)
	}
	for _, m := range structs(swap["others"]) {
		n, _ := m["devices"].(int)
		row := otherRow{Base: text(m, "base")}
		row.Says = fmt.Sprintf("%s another gateway: %s. This one sends as %s, and they do not listen to that.", many(n, "device here obeys", "devices here obey"), row.Base, text(s, "base"))
		if changes == 0 {
			row.Says += " This gateway does not let its ID be changed any more, so they have to learn the new one."
			out = append(out, row)
			continue
		}
		row.Can = "If this gateway replaces that one, it can take over its ID: then they obey again, and nothing has to be taught. " +
			"First switch the other one off, for good: two gateways with one ID confuse the devices."
		if at := when(m["heard"]); at != "" {
			row.Can += " It was heard last at " + at + "."
		}
		if mine > 0 {
			row.Can += fmt.Sprintf(" %s the ID that this one has now, and will not obey any more until taught or paired again.", many(mine, "device has learned", "devices have learned"))
		}
		if changes < endless {
			row.Can += fmt.Sprintf(" The ID of this gateway can be changed only %s.", many(changes, "more time", "more times"))
		}
		if changes == untold {
			row.Can += " This gateway does not say how often its ID can still be changed. Older ones, such as the USB 300, allow that ten times only."
		}
		out = append(out, row)
	}
	return out
}

type meanings struct {
	Sender string
	Rows   []meaning
}

type meaning struct {
	ID, Title string
	Values    []shownValue
}

// meaningsOf reads the last telegram of a sender as each profile there is.
func meaningsOf(sender string, strangers any) *meanings {
	out := &meanings{Sender: sender}
	for _, m := range structs(strangers) {
		b, err := hex.DecodeString(text(m, "data"))
		if m["sender"] != sender || err != nil {
			continue
		}
		for _, pkt := range new(Parser).Feed(b) {
			r, err := pkt.Radio()
			if err != nil {
				continue
			}
			for _, id := range slices.Sorted(maps.Keys(profileLines)) {
				// a shorter one would be read as well, but as a guess it says too little
				p := findProfile(id)
				if !slices.ContainsFunc(p.Cases, func(c telegramCase) bool { return p.kind(c.RORG) == r.RORG && c.Len == len(r.Payload) }) {
					continue
				}
				d, err := makeDevice(storedDevice{Sender: r.SenderID, Profile: id})
				if err != nil {
					continue
				}
				row, t := meaning{ID: id, Title: d.p.Title}, d.p.decode(r)
				for _, x := range t.Readings {
					if p := d.datapoint(valueKey(min(x.Channel, len(d.Channels)-1), x.Key)); p != nil {
						text := "not known"
						if !math.IsNaN(x.Value) {
							text = p.text(d.settle(min(x.Channel, len(d.Channels)-1), p, x.Value))
						}
						row.Values = append(row.Values, shownValue{Label: p.Label, Text: text})
					}
				}
				for _, x := range t.Presses {
					row.Values = append(row.Values, shownValue{Label: "Key", Text: dictionary.Points[x.Key].Label})
				}
				for _, ch := range t.Keys {
					row.Values = append(row.Values, shownValue{Label: "Key", Text: strings.TrimSpace(d.p.Channels[ch-1].Name + " down")})
				}
				if len(row.Values) > 0 {
					out.Rows = append(out.Rows, row)
				}
			}
		}
	}
	return out
}

// serialPorts names the ports of this system for the list of suggestions. None of them is opened.
func serialPorts() []string {
	const dir = "/dev/serial/by-id/"
	out := []string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if checkEndpoint(dir+e.Name()) == nil {
			out = append(out, dir+e.Name())
		}
	}
	return out
}

// mayChange asks the system about the session the gate let through. In doubt: no.
func mayChange(r *http.Request) bool {
	session := r.Header.Get("X-Occulite-Session")
	if session == "" {
		return false
	}
	// peek: without it the question would keep the session alive, and answer for a guest where there is none
	rq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, apiBase()+"/api/auth/v1/state?peek=1", nil)
	if err != nil {
		return false
	}
	rq.Header.Set("Authorization", "Bearer "+session)
	rs, err := (&http.Client{Timeout: 5 * time.Second}).Do(rq)
	if err != nil {
		return false
	}
	defer rs.Body.Close()
	var s struct {
		Authenticated bool     `json:"authenticated"`
		Level         string   `json:"level"`
		Scopes        []string `json:"scopes"`
	}
	if rs.StatusCode != http.StatusOK || json.NewDecoder(rs.Body).Decode(&s) != nil {
		return false
	}
	return s.Authenticated && (s.Level == "administer" || slices.Contains(s.Scopes, "*") || slices.Contains(s.Scopes, "rpc:admin"))
}

func servePage(addon string) error {
	httpClient.Timeout = 5 * time.Second // somebody is waiting
	return cgi.Serve(settingsPage(addon, mayChange))
}

func settingsPage(addon string, may func(*http.Request) bool) http.Handler {
	// change does what a form asks for, and says what went wrong.
	change := func(r *http.Request) string {
		said := func(what string, err error) string {
			if f, ok := err.(*Fault); ok {
				return what + ": " + f.Msg + "."
			}
			return what + ": the addon does not answer."
		}
		switch r.PostFormValue("do") {
		case "save":
			if _, err := call(addon, "eul32.configure", strings.TrimSpace(r.PostFormValue("endpoint"))); err != nil {
				return said("Not saved", err)
			}
			for range 15 { // show the result, not the attempt
				time.Sleep(200 * time.Millisecond)
				if v, _ := call(addon, "eul32.status"); v != nil && v.(M)["connecting"] != true {
					break
				}
			}
		case "add":
			if _, err := call(addon, "eul32.add", strings.TrimSpace(r.PostFormValue("sender")), r.PostFormValue("profile"), strings.TrimSpace(r.PostFormValue("name"))); err != nil {
				return said("Not added", err)
			}
		case "set":
			changes := M{}
			for name, v := range r.PostForm {
				if channel, key, ok := strings.Cut(name, "."); ok && len(v) == 1 {
					if changes[channel] == nil {
						changes[channel] = M{}
					}
					changes[channel].(M)[key] = v[0]
				}
			}
			if _, err := call(addon, "eul32.set", r.PostFormValue("address"), changes); err != nil {
				return said("Not saved", err)
			}
		case "remove":
			if _, err := call(addon, "eul32.remove", r.PostFormValue("sender")); err != nil {
				return said("Not removed", err)
			}
		case "replace":
			if _, err := call(addon, "eul32.replace", r.PostFormValue("address"), strings.TrimSpace(r.PostFormValue("by"))); err != nil {
				return said("Not exchanged", err)
			}
		case "room":
			if _, err := call(addon, "eul32.room", r.PostFormValue("address"), r.PostFormValue("room")); err != nil {
				return said("Not saved", err)
			}
		case "rename":
			devices, err := call(addon, "eul32.devices")
			names := M{}
			for _, m := range structs(devices) {
				if text(m, "address") == r.PostFormValue("address") {
					names = renamed(r.PostForm, m)
				}
			}
			if err == nil {
				_, err = call(addon, "eul32.rename", r.PostFormValue("address"), names)
			}
			if err != nil {
				return said("Not renamed", err)
			}
		case "teach", "learn":
			if _, err := call(addon, "eul32.teach", r.PostFormValue("address"), r.PostFormValue("do")); err != nil {
				return said("Not sent", err)
			}
		case "offset":
			n, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("offset")))
			if err != nil {
				return "Not saved: a number is needed."
			}
			if _, err := call(addon, "eul32.offset", r.PostFormValue("address"), n); err != nil {
				return said("Not saved", err)
			}
		case "key":
			if _, err := call(addon, "eul32.key", r.PostFormValue("sender"), strings.TrimSpace(r.PostFormValue("key"))); err != nil {
				return said("The key is as it was", err)
			}
		case "try":
			if _, err := call(addon, "eul32.try", r.PostFormValue("address"), r.PostFormValue("telegram")); err != nil {
				return said("Not sent", err)
			}
		case "send":
			if _, err := call(addon, "eul32.send", r.PostFormValue("address"), r.PostFormValue("what"), r.PostFormValue("model"), r.PostFormValue("contact")); err != nil {
				return said("Not sent", err)
			}
		case "reports":
			if _, err := call(addon, "eul32.reports", r.PostFormValue("on") == "yes", r.PostFormValue("contact")); err != nil {
				return said("Not saved", err)
			}
		case "encrypt", "clear":
			if _, err := call(addon, "eul32.encrypt", r.PostFormValue("address"), r.PostFormValue("do") == "encrypt"); err != nil {
				return said("Not done", err)
			}
		case "base":
			if _, err := call(addon, "eul32.base", r.PostFormValue("base")); err != nil {
				return said("The gateway may send as before: see below", err)
			}
		case "pair", "stop":
			if _, err := call(addon, "setInstallMode", r.PostFormValue("do") == "pair", int(pairingTime/time.Second)); err != nil {
				return said("Pairing is as it was", err)
			}
		default:
			return "Nothing was changed: unknown request."
		}
		return ""
	}
	h := func(w http.ResponseWriter, r *http.Request) {
		data := map[string]any{"Self": r.URL.Path, "May": may(r)}
		code, fail := http.StatusOK, ""
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodPost:
			if data["May"] != true {
				code, fail = http.StatusForbidden, "Nothing was changed: only an administrator can do that."
			} else if fail = change(r); fail == "" {
				http.Redirect(w, r, r.URL.Path+map[string]string{"try": "?tried=1", "send": "#help", "reports": "#help"}[r.PostFormValue("do")], http.StatusSeeOther)
				return
			} else {
				code = http.StatusUnprocessableEntity
			}
		default:
			w.Header().Set("Allow", "GET, HEAD, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		report := ""
		if how := r.URL.Query().Get("report"); how != "" && r.Method != http.MethodPost && data["May"] == true {
			if v, err := call(addon, "eul32.report"); err == nil {
				if report, _ = v.(string); how == "file" {
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.Header().Set("Content-Disposition", `attachment; filename="iface-eul32-report.txt"`)
					w.Header().Set("Cache-Control", "no-store")
					_, _ = io.WriteString(w, report)
					return
				}
			}
		}
		data["Report"] = report
		if v, err := call(addon, "eul32.status"); err != nil {
			if fail == "" {
				fail = "The addon does not answer."
				if errors.Is(err, syscall.ECONNREFUSED) {
					fail = "The addon does not run."
				}
			}
		} else if s, ok := v.(M); ok {
			data["S"], data["Endpoint"], data["Ports"], data["Gateway"] = s, s["endpoint"], serialPorts(), aboutGateway(s)
			pairing, _ := s["pairing"].(int)
			data["Pairing"], data["Guests"], data["Others"], data["Double"] = pairing, guestRows(s["guests"]), otherRows(s), doubleGateway(s)
			if swap, ok := s["swap"].(M); ok {
				data["Native"] = text(swap, "native")
			}
			posted := postedOf(s)
			data["Posted"], data["Kept"] = posted, reportsKept
			data["Wait"] = (s["connecting"] == true || pairing > 0 && r.URL.Query().Get("what") == "" || posted != nil && posted.Busy && data["May"] == true) && fail == "" && report == ""
			if r.Method == http.MethodPost && r.PostFormValue("do") == "save" {
				data["Endpoint"] = r.PostFormValue("endpoint") // what was typed, to correct it
			}
			devices, _ := call(addon, "eul32.devices")
			strangers, _ := call(addon, "eul32.candidates")
			var now map[string]string
			if pairing == 0 && len(structs(devices)) > 0 {
				now = namesNow(r.Context())
			}
			var tried *triedRow
			if r.URL.Query().Get("tried") != "" && r.Method != http.MethodPost && data["May"] == true {
				v, _ := call(addon, "eul32.tried")
				tried = triedOf(v, now)
			}
			if sender := r.URL.Query().Get("what"); sender != "" && r.Method != http.MethodPost {
				data["What"] = meaningsOf(sender, strangers)
			} else if tried != nil {
				data["Tried"], data["Wait"] = tried, !tried.Over && !tried.Waits && fail == "" && report == ""
			} else {
				rows, others := deviceRows(devices, now), strangerRows(strangers, now)
				exchanges(rows, others)
				data["Devices"], data["Strangers"], data["Profiles"], data["Unsaid"] = rows, others, profileChoices(), now == nil
				data["Begun"] = text(s, "endpoint") != "" || len(rows)+len(others) > 0
			}
		}
		data["Fail"] = fail
		var b bytes.Buffer
		if err := page.Execute(&b, data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
		w.WriteHeader(code)
		_, _ = w.Write(b.Bytes())
	}
	// a form on another site must not reach this page with the user's session
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(h))
}
