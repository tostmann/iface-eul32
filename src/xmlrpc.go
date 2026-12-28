// SPDX-License-Identifier: GPL-2.0-or-later

package main

// Minimal XML-RPC (Homematic flavour: ISO-8859-1), Go standard library only.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type M = map[string]any
type A = []any

// callbackCall preserves Homematic's required system.multicall wire layout:
// methodName first and as an untyped value, followed by params.
type callbackCall struct {
	method string
	params A
}

type Fault struct {
	Code int
	Msg  string
}

func (f *Fault) Error() string { return fmt.Sprintf("fault %d: %s", f.Code, f.Msg) }

func latin1(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r < ' ' && r != '\t' && r != '\n' && r != '\r', r == 0xfffe, r == 0xffff:
			b.WriteByte('?') // there is no way to write them in XML
		case r < 0x100:
			b.WriteByte(byte(r))
		default:
			fmt.Fprintf(&b, "&#%d;", r)
		}
	}
	return b.String()
}

func enc(b *strings.Builder, v any) {
	b.WriteString("<value>")
	switch x := v.(type) {
	case nil:
		b.WriteString("<string></string>")
	case string:
		b.WriteString("<string>" + latin1(x) + "</string>")
	case bool:
		if x {
			b.WriteString("<boolean>1</boolean>")
		} else {
			b.WriteString("<boolean>0</boolean>")
		}
	case int:
		fmt.Fprintf(b, "<i4>%d</i4>", x)
	case int64:
		fmt.Fprintf(b, "<i8>%d</i8>", x)
	case uint32:
		fmt.Fprintf(b, "<i8>%d</i8>", x)
	case float64:
		b.WriteString("<double>" + strconv.FormatFloat(x, 'f', 6, 64) + "</double>")
	case []string:
		b.WriteString("<array><data>")
		for _, e := range x {
			enc(b, e)
		}
		b.WriteString("</data></array>")
	case A:
		b.WriteString("<array><data>")
		for _, e := range x {
			enc(b, e)
		}
		b.WriteString("</data></array>")
	case callbackCall:
		b.WriteString("<struct><member><name>methodName</name><value>" + latin1(x.method) + "</value></member>")
		b.WriteString("<member><name>params</name>")
		enc(b, x.params)
		b.WriteString("</member></struct>")
	case M:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("<struct>")
		for _, k := range keys {
			b.WriteString("<member><name>" + latin1(k) + "</name>")
			enc(b, x[k])
			b.WriteString("</member>")
		}
		b.WriteString("</struct>")
	default:
		panic(fmt.Sprintf("xmlrpc: type %T", v))
	}
	b.WriteString("</value>")
}

type latinReader struct{ r io.Reader }

func (l latinReader) Read(p []byte) (int, error) {
	if len(p) < 2 {
		return 0, io.ErrShortBuffer
	}
	q := make([]byte, len(p)/2)
	n, err := l.r.Read(q)
	o := 0
	for _, c := range q[:n] {
		if c < 0x80 {
			p[o] = c
			o++
		} else {
			p[o], p[o+1] = 0xc0|c>>6, 0x80|c&0x3f
			o += 2
		}
	}
	return o, err
}

type node struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
	Kids    []node `xml:",any"`
}

func parse(r io.Reader) (*node, error) {
	d := xml.NewDecoder(r)
	d.CharsetReader = func(cs string, in io.Reader) (io.Reader, error) {
		if strings.EqualFold(cs, "utf-8") {
			return in, nil
		}
		return latinReader{in}, nil
	}
	var n node
	return &n, d.Decode(&n)
}

func (n *node) kid(name string) *node {
	for i := range n.Kids {
		if n.Kids[i].XMLName.Local == name {
			return &n.Kids[i]
		}
	}
	return &node{}
}

func (n *node) value() (any, error) {
	if len(n.Kids) == 0 {
		return n.Text, nil
	}
	k := &n.Kids[0]
	t := strings.TrimSpace(k.Text)
	switch k.XMLName.Local {
	case "string":
		return k.Text, nil
	case "i4", "int":
		return strconv.Atoi(t)
	case "i8":
		v, err := strconv.ParseInt(t, 10, 64)
		return v, err
	case "boolean":
		return t == "1", nil
	case "double":
		return strconv.ParseFloat(t, 64)
	case "array":
		out := A{}
		for i := range k.kid("data").Kids {
			v, err := k.kid("data").Kids[i].value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case "struct":
		out := M{}
		for i := range k.Kids {
			v, err := k.Kids[i].kid("value").value()
			if err != nil {
				return nil, err
			}
			out[k.Kids[i].kid("name").Text] = v
		}
		return out, nil
	}
	return nil, errors.New("xmlrpc: unknown type " + k.XMLName.Local)
}

func params(n *node) (A, error) {
	out := A{}
	for i := range n.kid("params").Kids {
		v, err := n.kid("params").Kids[i].kid("value").value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

const xmlHead = `<?xml version="1.0" encoding="ISO-8859-1"?>` + "\n"

func serve(h func(method string, p A) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		n, err := parse(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			http.Error(w, "bad xml", http.StatusBadRequest)
			return
		}
		p, err := params(n)
		var v any
		if err == nil {
			v, err = h(strings.TrimSpace(n.kid("methodName").Text), p)
		}
		var b strings.Builder
		b.WriteString(xmlHead + "<methodResponse>")
		if err != nil {
			f, ok := err.(*Fault)
			if !ok {
				f = &Fault{-1, err.Error()}
			}
			b.WriteString("<fault>")
			enc(&b, M{"faultCode": f.Code, "faultString": f.Msg})
			b.WriteString("</fault>")
		} else {
			b.WriteString("<params><param>")
			enc(&b, v)
			b.WriteString("</param></params>")
		}
		b.WriteString("</methodResponse>")
		w.Header().Set("Content-Type", "text/xml")
		w.Header().Set("Content-Length", strconv.Itoa(b.Len()))
		_, _ = io.WriteString(w, b.String())
	}
}

var (
	errUnreadable = errors.New("unreadable answer") // there was one, but nobody can make sense of it
	errNotRead    = errors.New("HTTP 400")          // the other side cannot make sense of the request
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

func call(url, method string, p ...any) (any, error) {
	var b strings.Builder
	b.WriteString(xmlHead + "<methodCall><methodName>" + method + "</methodName><params>")
	for _, v := range p {
		b.WriteString("<param>")
		enc(&b, v)
		b.WriteString("</param>")
	}
	b.WriteString("</params></methodCall>")
	r, err := httpClient.Post(url, "text/xml", bytes.NewReader([]byte(b.String())))
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusBadRequest {
		return nil, errNotRead
	}
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", r.Status)
	}
	n, err := parse(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errUnreadable, err)
	}
	if f := n.kid("fault"); len(f.Kids) > 0 {
		v, _ := f.kid("value").value()
		m, _ := v.(M)
		c, _ := m["faultCode"].(int)
		s, _ := m["faultString"].(string)
		return nil, &Fault{c, s}
	}
	ps, err := params(n)
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	return ps[0], nil
}
