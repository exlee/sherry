package uiproto_test

import (
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/uiproto"
	"axk.sh/sherry/internal/words"
)

// TestTextInputArgs checks that text_input keeps every known attribute,
// rejects other keys and is an input.
func TestTextInputArgs(t *testing.T) {
	t.Parallel()

	known := []string{uiproto.AttrLabel, uiproto.AttrPlaceholder, uiproto.AttrDefault}

	rapid.Check(t, func(rt *rapid.T) {
		attrs := rapid.MapOfN(rapid.SampledFrom(known), rapid.String(), 0, len(known)).Draw(rt, "attrs")

		args := make([]string, 0, len(attrs))
		for key, value := range attrs {
			args = append(args, key+"="+value)
		}

		element, err := uiproto.ParseArgs(string(uiproto.KindTextInput), args, "")
		if err != nil {
			rt.Fatalf("parse %q: %v", args, err)
		}

		if !reflect.DeepEqual(element.Attrs, attrs) && len(attrs)+len(element.Attrs) > 0 {
			rt.Fatalf("attrs %v, want %v", element.Attrs, attrs)
		}

		if !element.Input() {
			rt.Fatal("text_input is not an input")
		}

		key := rapid.StringMatching(`[a-z]{1,8}`).Filter(func(k string) bool { return !slices.Contains(known, k) }).Draw(rt, "unknown")

		if _, err := uiproto.ParseArgs(string(uiproto.KindTextInput), append(args, key+"=x"), ""); !errors.Is(err, uiproto.ErrArgument) {
			rt.Fatalf("unknown key %q: %v", key, err)
		}
	})
}

// TestSendRoundTrip checks that the element and run reach the socket intact
// and that Send returns the reply value or the reply error.
func TestSendRoundTrip(t *testing.T) {
	t.Parallel()

	// Unix socket paths are short; t.TempDir can exceed the limit.
	dir, err := os.MkdirTemp("", "uip") //nolint:usetesting // t.TempDir paths exceed the Unix socket limit.
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	path := filepath.Join(dir, "s")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	rapid.Check(t, func(rt *rapid.T) {
		element := elementGen().Draw(rt, "element")
		run := rapid.String().Draw(rt, "run")
		reply := uiproto.Reply{Value: rapid.String().Draw(rt, "value")}

		if rapid.Bool().Draw(rt, "fail") {
			reply.Error = rapid.StringMatching(`[a-z ]{1,20}`).Draw(rt, "error")
		}

		got := make(chan uiproto.Request, 1)

		go func() {
			conn, err := listener.Accept()
			if err != nil {
				close(got)

				return
			}
			defer func() { _ = conn.Close() }()

			req, err := uiproto.ReadRequest(conn)
			if err == nil {
				_ = uiproto.WriteReply(conn, reply)
			}

			got <- req
		}()

		value, err := uiproto.Send(t.Context(), path, run, element)

		req := <-got
		if req.Run != run || !reflect.DeepEqual(req.Element, element) {
			rt.Fatalf("request %+v, want run %q element %+v", req, run, element)
		}

		if reply.Error != "" {
			if !errors.Is(err, uiproto.ErrRejected) {
				rt.Fatalf("error reply: %v", err)
			}

			return
		}

		if err != nil || value != reply.Value {
			rt.Fatalf("value %q err %v, want %q", value, err, reply.Value)
		}
	})
}

// TestInputIDStable checks that the ID of an input is its name, or a hash
// that depends only on the attributes, and that the variable name is a
// shell identifier.
func TestInputIDStable(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		attrs := rapid.MapOfN(rapid.SampledFrom([]string{uiproto.AttrLabel, uiproto.AttrPlaceholder, uiproto.AttrDefault}), rapid.String(), 0, 3).Draw(rt, "attrs")
		element := uiproto.Element{Kind: uiproto.KindTextInput, Attrs: attrs}
		copied := uiproto.Element{Kind: uiproto.KindTextInput, Attrs: maps.Clone(attrs)}

		if element.InputID() != copied.InputID() || !words.IsIdent(uiproto.VarName(element.InputID())) {
			rt.Fatalf("id %q, copy %q", element.InputID(), copied.InputID())
		}

		name := rapid.StringMatching(`[A-Za-z0-9_]{1,8}`).Draw(rt, "name")
		named := uiproto.Element{Kind: uiproto.KindTextInput, Attrs: map[string]string{uiproto.AttrName: name}}

		if named.InputID() != name {
			rt.Fatalf("named id %q, want %q", named.InputID(), name)
		}
	})
}
