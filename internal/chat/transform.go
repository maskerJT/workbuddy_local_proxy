package chat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
)

const (
	cacheDetailsKey = "cache_write_tokens_details"
	maxSSEEventSize = 64 << 20
)

// Only the two Responses API envelopes are relevant. Never recursively walk
// tool inputs, model output, metadata, or the user's own JSON fields.
func stripCacheDetails(envelope map[string]any) bool {
	usage, _ := envelope["usage"].(map[string]any)
	details, _ := usage["input_tokens_details"].(map[string]any)
	value, exists := details[cacheDetailsKey]
	if !exists {
		return false
	}
	if _, numeric := value.(json.Number); numeric {
		return false
	}
	delete(details, cacheDetailsKey)
	return true
}

func normalizeJSON(data []byte) ([]byte, bool) {
	if !bytes.Contains(data, []byte(cacheDetailsKey)) || !json.Valid(data) {
		return data, false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // Preserve token counts and other large integers.
	var root map[string]any
	if err := decoder.Decode(&root); err != nil {
		return data, false
	}
	response, _ := root["response"].(map[string]any)
	changed := stripCacheDetails(root)
	if changedResponse := stripCacheDetails(response); !changed && !changedResponse {
		return data, false
	}
	result, err := json.Marshal(root)
	if err != nil {
		return data, false
	}
	return result, true
}

// Keep line terminators intact, including a CRLF split across two reads.
func sseLineLength(data []byte, atEOF bool) int {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		end := i + 1
		if data[i] == '\r' {
			if end == len(data) && !atEOF {
				return 0
			}
			if end < len(data) && data[end] == '\n' {
				end++
			}
		}
		return end
	}
	if atEOF {
		return len(data)
	}
	return 0
}

func sseData(line []byte) ([]byte, bool) {
	if bytes.Equal(line, []byte("data")) {
		return nil, true
	}
	value, ok := bytes.CutPrefix(line, []byte("data:"))
	return bytes.TrimPrefix(value, []byte(" ")), ok
}

func eventPayload(raw []byte) ([]byte, int) {
	// SSE joins multiple data fields with a newline before parsing JSON.
	var payload bytes.Buffer
	lastData := -1
	for pos := 0; pos < len(raw); {
		n := sseLineLength(raw[pos:], true)
		line := raw[pos : pos+n]
		if value, ok := sseData(bytes.TrimRight(line, "\r\n")); ok {
			if lastData >= 0 {
				payload.WriteByte('\n')
			}
			payload.Write(value)
			lastData = pos
		}
		pos += n
	}
	return payload.Bytes(), lastData
}

func normalizeEvent(raw []byte) ([]byte, bool) {
	// Most events are text deltas. Pass these through byte for byte.
	if !bytes.Contains(raw, []byte(cacheDetailsKey)) {
		return raw, false
	}

	payload, lastData := eventPayload(raw)
	fixed, changed := normalizeJSON(payload)
	if !changed {
		return raw, false
	}

	// Replace the data fields by a single line, preserving comments, IDs,
	// retry hints, event names and the original final line terminator.
	var out bytes.Buffer
	for pos := 0; pos < len(raw); {
		n := sseLineLength(raw[pos:], true)
		line := raw[pos : pos+n]
		field := bytes.TrimRight(line, "\r\n")
		if _, ok := sseData(field); !ok {
			out.Write(line)
		} else if pos == lastData {
			out.WriteString("data: ")
			out.Write(fixed)
			out.Write(line[len(field):])
		}
		pos += n
	}
	return out.Bytes(), true
}

// forwardSSE buffers only one event, not the whole streamed response.
func forwardSSE(dst http.ResponseWriter, src io.Reader) (int, error) {
	return forwardLimitedSSE(dst, src, maxSSEEventSize)
}

func forwardLimitedSSE(dst http.ResponseWriter, src io.Reader, limit int) (int, error) {
	return streamEvents(dst, src, limit, func(raw []byte) ([]byte, bool, error) {
		out, changed := normalizeEvent(raw)
		return out, changed, nil
	})
}

func streamEvents(dst http.ResponseWriter, src io.Reader, limit int, transform func([]byte) ([]byte, bool, error)) (int, error) {
	scanner := bufio.NewScanner(src)
	scanner.Buffer(make([]byte, min(32<<10, limit)), limit)
	// Scanner may call the split function repeatedly for a long line.
	// Recheck only the final byte of a previous chunk (a possible CR).
	offset := 0
	scanner.Split(func(data []byte, eof bool) (int, []byte, error) {
		n := sseLineLength(data[offset:], eof)
		if n == 0 {
			offset = max(0, len(data)-1)
			return 0, nil, nil
		}
		n += offset
		offset = 0
		return n, data[:n], nil
	})
	controller := http.NewResponseController(dst)
	var event bytes.Buffer
	changes := 0
	send := func() error {
		data, changed, err := transform(event.Bytes())
		if err != nil {
			return err
		}
		if _, err := dst.Write(data); err != nil {
			return err
		}
		if err := controller.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if changed {
			changes++
		}
		event.Reset()
		return nil
	}
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) > limit-event.Len() {
			return changes, errors.New("SSE event exceeds size limit")
		}
		event.Write(line)
		if line[0] == '\r' || line[0] == '\n' {
			if err := send(); err != nil {
				return changes, err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return changes, err
	}
	if event.Len() > 0 {
		if err := send(); err != nil {
			return changes, err
		}
	}
	return changes, nil
}

// SelfCheck verifies both response formats using synthetic offline data.
func SelfCheck() bool {
	const sample = `{"usage":{"input_tokens_details":{"cache_write_tokens_details":{"ttl_12h_tokens":4},"cached_tokens":7}}}`
	const expected = `{"usage":{"input_tokens_details":{"cached_tokens":7}}}`
	got, ok := normalizeJSON([]byte(sample))
	if !ok || !bytes.Equal(got, []byte(expected)) {
		return false
	}
	event := func(body string) string { return "data: {\"response\":" + body + "}\n\ndata: [DONE]\n\n" }
	dst := httptest.NewRecorder()
	n, err := forwardSSE(dst, strings.NewReader(event(sample)))
	return err == nil && n == 1 && dst.Flushed && dst.Body.String() == event(expected)
}
