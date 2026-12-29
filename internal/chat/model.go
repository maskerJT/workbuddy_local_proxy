package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
)

const (
	SolModel   = "gpt-6.2-sol"
	AstraModel = "gpt-6.3-astra"
)

func selectable(model string) bool { return model == SolModel || model == AstraModel }

// Only the desktop controls set this in-memory preference. The zero value
// preserves the model chosen by the client and the original streaming path.
func (p *Proxy) SetModelOverride(model string) bool {
	if model != "" && !selectable(model) {
		return false
	}
	p.mu.Lock()
	p.override = model
	p.mu.Unlock()
	return true
}

func (p *Proxy) ModelOverride() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.override
}

// Skip arbitrary input, tools and metadata without decoding them into Go
// values. Only the byte range of the top-level model string may change.
type skippedValue struct{}

func (*skippedValue) UnmarshalJSON([]byte) error { return nil }

var errModelRequest = errors.New("invalid or ambiguous model request")

func requestModel(body []byte) (current string, start, end int, err error) {
	d := json.NewDecoder(bytes.NewReader(body))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return "", 0, 0, errModelRequest
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return "", 0, 0, errModelRequest
		}
		if key != "model" {
			if name, ok := key.(string); !ok || strings.EqualFold(name, "model") {
				return "", 0, 0, errModelRequest
			}
			if d.Decode(&skippedValue{}) != nil {
				return "", 0, 0, errModelRequest
			}
			continue
		}
		if end != 0 {
			return "", 0, 0, errModelRequest
		}
		before := int(d.InputOffset())
		if d.Decode(&current) != nil {
			return "", 0, 0, errModelRequest
		}
		end = int(d.InputOffset())
		if current != "" {
			// InputOffset after the key precedes the colon and whitespace.
			start = before + bytes.IndexByte(body[before:end], '"')
		}
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') || len(bytes.TrimSpace(body[d.InputOffset():])) != 0 {
		return "", 0, 0, errModelRequest
	}
	return current, start, end, nil
}

func replaceModel(body []byte, target string) ([]byte, error) {
	current, start, end, err := requestModel(body)
	if err != nil {
		return nil, err
	}
	if !selectable(current) || current == target {
		return body, nil
	}
	updated := []byte(`"` + target + `"`)
	return slices.Replace(body, start, end, updated...), nil
}

func (p *Proxy) pinRequest(w http.ResponseWriter, req *http.Request, target string) bool {
	body, err := io.ReadAll(req.Body)
	if err == nil {
		body, err = replaceModel(body, target)
	}
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			p.fail(w, "local", 413, "size", "Request exceeds 96 MiB.")
		} else {
			p.fail(w, "local", 400, "format", "Invalid request or duplicate model field.")
		}
		return false
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	return true
}
