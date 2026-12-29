package chat

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestDesktopModelChoice(t *testing.T) {
	const sol = `{ "input":[{"model":"gpt-6.2-sol","text":"gpt-6.2-sol"}], "model" : "gpt-6.2-sol", "stream":true,"metadata":{"value":9007199254740993} }`
	astra := strings.Replace(sol, ` : "gpt-6.2-sol"`, ` : "gpt-6.3-astra"`, 1)
	const escaped = `{"mo\u0064el" : "gpt-6.\u0032-sol", "input":"hi"}`
	const unknown = `{"model":"another-model","tools":[{"model":"gpt-6.2-sol"}]}`
	for _, path := range []string{"/v1/responses", "/v1/responses/compact"} {
		var want string
		calls := 0
		p := newProxy(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			got, err := io.ReadAll(req.Body)
			if err != nil || string(got) != want || req.URL.Path != path || req.Header.Get("Authorization") != "Bearer local-fixture" {
				t.Fatal("unexpected model, bytes or headers", string(got))
			}
			if req.ContentLength >= 0 && req.ContentLength != int64(len(got)) {
				t.Fatal("bad content length")
			}
			return response(200, "application/json", usageFixture), nil
		}))
		if p.ModelOverride() != "" {
			t.Fatal("expected follow mode at startup")
		}
		for i, tc := range []struct{ target, in, out string }{
			{"", astra, astra}, {AstraModel, sol, astra}, {AstraModel, astra, astra},
			{SolModel, astra, sol}, {SolModel, unknown, unknown},
			{AstraModel, escaped, `{"mo\u0064el" : "gpt-6.3-astra", "input":"hi"}`},
			{"", sol, sol},
		} {
			if !p.SetModelOverride(tc.target) || p.SetModelOverride("unlisted") || p.ModelOverride() != tc.target {
				t.Fatal("choice changed unexpectedly")
			}
			want = tc.out
			r := fixtureProbeRequest(path, tc.in)
			if i%2 == 1 {
				r.ContentLength = -1
			}
			w := send(p, r)
			if calls != i+1 || w.Code != 200 || w.Body.String() != fixedFixture {
				t.Fatal(i, calls, w.Code)
			}
		}
	}
}

func TestModelOverrideRejectsMalformed(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected upstream call"); return nil, nil }))
	p.SetModelOverride(AstraModel)
	for _, s := range []string{`{"model":"gpt-6.2-sol","mo\u0064el":"gpt-6.2-sol"}`, `{"model":`, `{}{}`, `[]`, `{"input":}`} {
		if send(p, fixtureProbeRequest("/v1/responses", s)).Code != 400 {
			t.Fatal("expected local rejection", s)
		}
	}
}

func TestModelProbeUsesConfiguredID(t *testing.T) {
	for _, id := range []string{SolModel, AstraModel, "other"} {
		p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
			var b struct {
				Model     string
				Reasoning *struct{ Effort string }
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || b.Model != id {
				t.Fatal("probe model changed")
			}
			if selectable(id) && (b.Reasoning == nil || b.Reasoning.Effort != "low") || !selectable(id) && b.Reasoning != nil {
				t.Fatal("unexpected probe reasoning")
			}
			return response(200, "application/json", strings.ReplaceAll(probeReplyFixture, SolModel, id)), nil
		}))
		p.SetModelOverride(SolModel)
		w := send(p, fixtureProbeRequest("/v1/chat/completions", strings.ReplaceAll(probeFixture, SolModel, id)))
		if w.Code != 200 || p.Snapshot().Probes != 1 {
			t.Fatal("probe failed")
		}
	}
}

func TestConcurrentModelSelection(t *testing.T) {
	p := newProxy(testHost, nil)
	var wg sync.WaitGroup
	for _, id := range []string{"", SolModel, AstraModel} {
		wg.Go(func() {
			for range 500 {
				p.SetModelOverride(id)
				if value := p.ModelOverride(); value != "" && !selectable(value) {
					t.Error("invalid selection")
				}
			}
		})
	}
	wg.Wait()
}
