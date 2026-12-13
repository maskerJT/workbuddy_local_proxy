package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
)

const usageFixture = `{"usage":{"input_tokens_details":{"cached_tokens":4,"cache_write_tokens_details":{"short":3}}}}`
const fixedFixture = `{"usage":{"input_tokens_details":{"cached_tokens":4}}}`

func TestNormalizeJSON(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"direct", usageFixture, fixedFixture},
		{"stream envelope", `{"response":` + usageFixture + `}`, `{"response":` + fixedFixture + `}`},
		{"both", `{"response":` + usageFixture + `,` + usageFixture[1:], `{"response":` + fixedFixture + `,` + fixedFixture[1:]},
		{"null", strings.Replace(usageFixture, `{"short":3}`, "null", 1), fixedFixture},
		{"array", strings.Replace(usageFixture, `{"short":3}`, "[4]", 1), fixedFixture},
		{"numeric string", strings.Replace(usageFixture, `{"short":3}`, `"4"`, 1), fixedFixture},
		{"numeric", strings.Replace(usageFixture, `{"short":3}`, "1.25e2", 1), ""},
		{"different path", `{"output":[` + usageFixture + `]}`, ""},
		{"absent", "  " + fixedFixture + "\n", ""},
		{"invalid", usageFixture + "?", ""},
		{"non-object", "[" + usageFixture + "]", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := normalizeJSON([]byte(tc.input))
			want := tc.want
			if want == "" {
				want = tc.input
			}
			if changed != (want != tc.input) || string(got) != want {
				t.Fatalf("changed=%v, got %s, want %s", changed, got, want)
			}
			again, changed := normalizeJSON(got)
			if changed || !bytes.Equal(again, got) {
				t.Fatal("not idempotent")
			}
		})
	}
}

func TestPreserveToolData(t *testing.T) {
	const args = `{"cache_write_tokens_details":{"expr":"a < b && b > c"},"n":9007199254740993}`
	raw, _ := json.Marshal(args)
	input := `{"sequence_number":9007199254740993,"arguments":` + string(raw) +
		`,"text":"测试🐳","metadata":` + usageFixture + `,"response":` + usageFixture + `}`
	out, changed := normalizeJSON([]byte(input))
	var got struct {
		Sequence  int64 `json:"sequence_number"`
		Arguments string
		Text      string
		Metadata  json.RawMessage
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !changed || got.Sequence != 9007199254740993 || got.Arguments != args || got.Text != "测试🐳" ||
		!bytes.Contains(got.Metadata, []byte(cacheDetailsKey)) {
		t.Fatalf("data outside the target path changed: %s", out)
	}
}

func TestForwardSSE(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n", "\r"} {
		t.Run(strings.NewReplacer("\r", "CR", "\n", "LF").Replace(eol), func(t *testing.T) {
			pre := strings.Join([]string{
				": heartbeat", "", "event: response.output_text.delta",
				`data: {"delta":"说你好","n":5}`, "", "id: 9", "retry: 1700", "event: response.completed", "",
			}, eol)
			fields := strings.Join([]string{`data: {"response":`, ": comment", "data:" + usageFixture + "}", "", ""}, eol)
			fixed := strings.Join([]string{": comment", `data: {"response":` + fixedFixture + "}", "", ""}, eol)
			suffix := "data: [DONE]" + eol + eol
			src := iotest.OneByteReader(strings.NewReader(pre + fields + suffix))
			w := httptest.NewRecorder()
			n, err := forwardSSE(w, src)
			if err != nil || n != 1 || !w.Flushed || w.Body.String() != pre+fixed+suffix {
				t.Fatalf("changed=%d, err=%v, output=%q", n, err, w.Body.String())
			}
		})
	}
}

func TestForwardSSEFinalEvent(t *testing.T) {
	untouched := "data: " + strings.Repeat("x", 120000) + "\n\n: cache_write_tokens_details\n\n"
	src := strings.NewReader(untouched + "data: " + usageFixture)
	w := httptest.NewRecorder()
	n, err := forwardSSE(w, src)
	if err != nil || n != 1 || w.Body.String() != untouched+"data: "+fixedFixture {
		t.Fatalf("changed=%d, err=%v, length=%d", n, err, w.Body.Len())
	}
}

type beforeSecondEvent struct {
	t *testing.T
	w *httptest.ResponseRecorder
}

func (s beforeSecondEvent) Read([]byte) (int, error) {
	if !s.w.Flushed || s.w.Body.String() != "data: first\n\n" {
		s.t.Fatal("previous event was not flushed")
	}
	return 0, io.ErrUnexpectedEOF
}

func TestForwardSSEFlushBeforeReadingMore(t *testing.T) {
	w := httptest.NewRecorder()
	src := io.MultiReader(strings.NewReader("data: first\n\n"), beforeSecondEvent{t, w})
	if _, err := forwardSSE(w, src); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("upstream error not propagated: %v", err)
	}
}

func TestForwardSSESizeLimit(t *testing.T) {
	// Enforce both line and total event limits. Multiple small events are OK.
	for _, input := range []string{"data: 0123456789012345\n\n", "data: a\ndata: b\n\n"} {
		w := httptest.NewRecorder()
		if _, err := forwardLimitedSSE(w, strings.NewReader(input), 16); err == nil || w.Body.Len() != 0 {
			t.Fatalf("oversize event forwarded: %q", input)
		}
	}
	input := strings.Repeat("data: x\n\n", 5)
	w := httptest.NewRecorder()
	if _, err := forwardLimitedSSE(w, strings.NewReader(input), 16); err != nil || w.Body.String() != input {
		t.Fatalf("short events not forwarded: %v", err)
	}
}

type disconnectedClient struct{ *httptest.ResponseRecorder }

func (disconnectedClient) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestForwardSSEWriteFailure(t *testing.T) {
	w := disconnectedClient{httptest.NewRecorder()}
	n, err := forwardSSE(w, strings.NewReader("data: "+usageFixture+"\n\n"))
	if !errors.Is(err, io.ErrClosedPipe) || n != 0 {
		t.Fatalf("changed=%d, error=%v", n, err)
	}
}
