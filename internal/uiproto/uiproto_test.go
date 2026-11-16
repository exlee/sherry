package uiproto_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/uiproto"
)

func elementGen() *rapid.Generator[uiproto.Element] {
	return rapid.Custom(func(t *rapid.T) uiproto.Element {
		fields := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) uiproto.Field {
			return uiproto.Field{
				Name:  rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "name"),
				Value: rapid.String().Draw(t, "value"),
			}
		}), 0, 3).Draw(t, "fields")
		if len(fields) == 0 {
			fields = nil
		}

		return uiproto.Element{
			Kind:   rapid.SampledFrom(uiproto.Kinds()).Draw(t, "kind"),
			Attrs:  rapid.MapOfN(rapid.StringMatching(`[a-z]{1,5}`), rapid.String(), 0, 3).Draw(t, "attrs"),
			Fields: fields,
			Body:   rapid.String().Draw(t, "body"),
		}
	})
}

// streamGen draws a stream of text pieces, ANSI noise and encoded elements.
func streamGen(t *rapid.T) ([]byte, []uiproto.Element) {
	var (
		stream   []byte
		elements []uiproto.Element
	)

	for range rapid.IntRange(0, 8).Draw(t, "parts") {
		switch rapid.IntRange(0, 2).Draw(t, "part") {
		case 0:
			stream = append(stream, rapid.SliceOf(rapid.Byte()).Draw(t, "text")...)
		case 1:
			stream = append(stream, rapid.SampledFrom([]string{"\x1b[31m", "\x1b]0;title\x07", "\x1b]77", "\x1b"}).Draw(t, "ansi")...)
		default:
			element := elementGen().Draw(t, "element")

			encoded, err := uiproto.Encode(element)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}

			stream = append(stream, encoded...)
			elements = append(elements, element)
		}
	}

	return stream, elements
}

func run(splitter *uiproto.Splitter, chunks [][]byte) []uiproto.Event {
	var events []uiproto.Event

	for _, chunk := range chunks {
		events = append(events, splitter.Write(chunk)...)
	}

	return merge(append(events, splitter.Flush()...))
}

// merge joins adjacent text events, so that event lists compare by content.
func merge(events []uiproto.Event) []uiproto.Event {
	var out []uiproto.Event

	for _, event := range events {
		if event.Element == nil && len(out) > 0 && out[len(out)-1].Element == nil {
			out[len(out)-1].Text = append(out[len(out)-1].Text, event.Text...)

			continue
		}

		out = append(out, event)
	}

	return out
}

func cut(t *rapid.T, stream []byte) [][]byte {
	var chunks [][]byte

	for len(stream) > 0 {
		n := rapid.IntRange(1, len(stream)).Draw(t, "chunk")
		chunks = append(chunks, stream[:n])
		stream = stream[n:]
	}

	return chunks
}

// TestSplitterChunkInvariant checks that any chunking of a stream gives the
// same events as writing the stream at once.
func TestSplitterChunkInvariant(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		stream, _ := streamGen(t)

		whole := run(&uiproto.Splitter{}, [][]byte{stream})
		chunked := run(&uiproto.Splitter{}, cut(t, stream))

		if !reflect.DeepEqual(whole, chunked) {
			t.Fatalf("whole %v != chunked %v", whole, chunked)
		}
	})
}

// TestSplitterFindsElements checks that every encoded element comes out in
// order.
func TestSplitterFindsElements(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		stream, want := streamGen(t)

		var got []uiproto.Element

		for _, event := range run(&uiproto.Splitter{}, cut(t, stream)) {
			if event.Element != nil {
				got = append(got, *event.Element)
			}
		}

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("elements %v, want %v", got, want)
		}
	})
}

// TestTextWithoutElementsPassesThrough checks that a stream without encoded
// elements comes out byte for byte.
func TestTextWithoutElementsPassesThrough(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		stream := rapid.SliceOf(rapid.Byte()).Draw(t, "stream")

		var text []byte

		for _, event := range run(&uiproto.Splitter{}, cut(t, stream)) {
			if event.Element != nil {
				t.Skip("random bytes formed an element")
			}

			text = append(text, event.Text...)
		}

		if !bytes.Equal(text, stream) {
			t.Fatalf("text %q, want %q", text, stream)
		}
	})
}

// TestFormArgs checks that form arguments split into attributes and fields
// and that the force prefix turns an attribute name into a field.
func TestFormArgs(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		target := "https://" + rapid.StringMatching(`[a-z]{1,8}\.test/[a-z]{0,5}`).Draw(t, "target")
		method := rapid.SampledFrom(uiproto.Methods()).Draw(t, "method")
		fields := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) uiproto.Field {
			return uiproto.Field{
				Name:  rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "name"),
				Value: rapid.String().Draw(t, "value"),
			}
		}), 0, 4).Draw(t, "fields")

		args := make([]string, 0, len(fields)+2)
		args = append(args, uiproto.AttrAction+"="+method, uiproto.AttrTarget+"="+target)

		for _, field := range fields {
			args = append(args, uiproto.ForceField+field.Name+"="+field.Value)
		}

		element, err := uiproto.ParseArgs(string(uiproto.KindForm), args, "")
		if err != nil {
			t.Fatalf("parse %q: %v", args, err)
		}

		if element.Attrs[uiproto.AttrTarget] != target || element.Attrs[uiproto.AttrAction] != method {
			t.Fatalf("attrs %v", element.Attrs)
		}

		if len(fields) == 0 {
			fields = nil
		}

		if !reflect.DeepEqual(element.Fields, fields) {
			t.Fatalf("fields %v, want %v", element.Fields, fields)
		}
	})
}

func FuzzSplitter(f *testing.F) {
	encoded, _ := uiproto.Encode(uiproto.Element{Kind: uiproto.KindLink, Attrs: map[string]string{uiproto.AttrURL: "x"}})
	f.Add(append([]byte("abc\x1b[0m"), encoded...), uint8(3))

	f.Fuzz(func(t *testing.T, stream []byte, step uint8) {
		size := int(step%16) + 1

		var chunks [][]byte
		for i := 0; i < len(stream); i += size {
			chunks = append(chunks, stream[i:min(i+size, len(stream))])
		}

		if !reflect.DeepEqual(run(&uiproto.Splitter{}, [][]byte{stream}), run(&uiproto.Splitter{}, chunks)) {
			t.Fatalf("chunking changed events for %q", stream)
		}
	})
}

func BenchmarkSplitter(b *testing.B) {
	encoded, _ := uiproto.Encode(uiproto.Element{Kind: uiproto.KindHTML, Body: "<b>x</b>"})
	stream := bytes.Repeat(append([]byte("line of output \x1b[32mok\x1b[0m\n"), encoded...), 500)

	b.ReportAllocs()
	b.SetBytes(int64(len(stream)))

	for b.Loop() {
		var splitter uiproto.Splitter
		for i := 0; i < len(stream); i += 4096 {
			_ = splitter.Write(stream[i:min(i+4096, len(stream))])
		}

		_ = splitter.Flush()
	}
}

// TestRender checks that render wraps the content in marker lines for the
// mode and back to text, and that other modes fail.
func TestRender(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		mode := rapid.SampledFrom(uiproto.OutputModes()).Draw(rt, "mode")
		content := rapid.String().Draw(rt, "content")

		out, err := uiproto.Render(mode, content)
		if err != nil {
			rt.Fatal(err)
		}

		if content != "" && !strings.HasSuffix(out, "\n") {
			rt.Fatalf("render %q does not end a line", out)
		}

		body := out
		if mode != uiproto.OutputText {
			lines := strings.SplitAfter(strings.TrimSuffix(out, "\n"), "\n")
			first, last := lines[0], lines[len(lines)-1]

			if !strings.HasPrefix(first, uiproto.OutputMarker) || !strings.Contains(first, mode) ||
				!strings.HasPrefix(last, uiproto.OutputMarker) || !strings.Contains(last, uiproto.OutputText) {
				rt.Fatalf("render %q misses the marker lines", out)
			}

			body = strings.Join(lines[1:len(lines)-1], "")
		}

		if strings.TrimSuffix(body, "\n") != strings.TrimSuffix(content, "\n") {
			rt.Fatalf("body %q, content %q", body, content)
		}

		other := rapid.String().Filter(func(s string) bool { return !slices.Contains(uiproto.OutputModes(), s) }).Draw(rt, "other")
		if _, err := uiproto.Render(other, content); !errors.Is(err, uiproto.ErrArgument) {
			rt.Fatalf("mode %q: %v", other, err)
		}
	})
}
