package chat

import (
	"io"
	"mime"
	"net/http"

	"workbuddy_local_proxy/internal/upstream"
)

const maxJSONSize = 64 << 20

func (p *proxy) writeResponse(w http.ResponseWriter, kind string, res *http.Response, test *connectionProbe) {
	h := w.Header()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		p.fail(w, kind, 502, "upstream", "Unexpected upstream redirect refused.")
		return
	}
	for _, key := range []string{"X-Request-Id", "Retry-After", "OpenAI-Processing-Ms", "X-Ratelimit-Remaining-Requests", "X-Ratelimit-Remaining-Tokens"} {
		if v := res.Header.Get(key); v != "" {
			h.Set(key, v)
		}
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	switch {
	case res.StatusCode >= 400:
		p.writeUpstreamError(w, kind, res, media)
	case test != nil:
		p.writeProbe(w, res, media, test)
	case media == "text/event-stream":
		p.writeStream(w, kind, res)
	case media == "application/json":
		p.writeJSON(w, kind, res)
	default:
		p.fail(w, kind, 502, "format", "Expected JSON or an event stream from OpenAI.")
	}
}

func (p *proxy) writeUpstreamError(w http.ResponseWriter, kind string, res *http.Response, media string) {
	if media == "application/json" {
		w.Header().Set("Content-Type", media)
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, res.Body)
	p.record(kind, res.StatusCode, 0, "upstream")
}

func (p *proxy) writeProbe(w http.ResponseWriter, res *http.Response, media string, test *connectionProbe) {
	const maxReply = 1 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
	if err != nil || len(data) > maxReply || media != "application/json" || !test.reply(w, data) {
		p.fail(w, "probe", 502, "probe", "OpenAI did not return a completed text response to the connection test.")
		return
	}
	p.record("probe", 200, 0, "")
}

func (p *proxy) writeStream(w http.ResponseWriter, kind string, res *http.Response) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(res.StatusCode)
	_ = http.NewResponseController(w).Flush()
	count, err := forwardSSE(w, res.Body)
	if err != nil {
		p.record(kind, res.StatusCode, count, "stream")
		// Never report a clean EOF for a truncated response.
		panic(http.ErrAbortHandler)
	}
	p.record(kind, res.StatusCode, count, "")
}

func (p *proxy) writeJSON(w http.ResponseWriter, kind string, res *http.Response) {
	body, err := io.ReadAll(io.LimitReader(res.Body, maxJSONSize+1))
	if err != nil {
		p.fail(w, kind, 502, upstream.Issue(err), "Upstream response was interrupted.")
		return
	}
	if len(body) > maxJSONSize {
		p.fail(w, kind, 502, "size", "JSON response exceeds 64 MiB. Try streaming.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	result, patched := normalizeJSON(body)
	n := 0
	if patched {
		n = 1
	}
	p.record(kind, res.StatusCode, n, "")
	w.WriteHeader(res.StatusCode)
	_, _ = w.Write(result)
}
