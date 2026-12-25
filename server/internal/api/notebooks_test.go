// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

// The notebook endpoints expose the shared project inputs that the model
// wrapper declares. The gateway keeps the envelope, forwards the optimistic
// base hash unchanged and requires the configured bearer token.

func TestNotebookProxyEnvelope(t *testing.T) {
	py, pyURL := newFakePy(t)
	env := newEditEnv(t, pyURL)
	payload := `{"modelId":"` + env.modelID + `","adapter":"simplecadapi-v2","notebooks":[{"path":"skill-work/p/part.py","sha256":"` + "a" + `","content":"cell\n","declared":true}]}`
	py.set("GET", "/models/"+env.modelID+"/notebooks", 200, payload)
	py.set("PUT", "/models/"+env.modelID+"/notebooks", 200, `{"path":"skill-work/p/part.py","updated":true}`)
	for _, rt := range []struct {
		method string
		body   string
	}{{"GET", ""}, {"PUT", `{"path":"skill-work/p/part.py","content":"cell\n","baseHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`}} {
		rec := doEditReq(t, env.mux, rt.method, "/api/v1/models/"+env.modelID+"/notebooks", rt.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s notebooks: status = %d body = %s", rt.method, rec.Code, rec.Body)
		}
		e := decodeEnv(t, rec)
		if e.Code != 0 || e.Message == "" {
			t.Fatalf("%s notebooks: envelope = %+v", rt.method, e)
		}
		var got any
		if err := json.Unmarshal(e.Data, &got); err != nil {
			t.Fatalf("%s notebooks: data is not JSON: %v", rt.method, err)
		}
		if rt.method == "GET" {
			var want any
			if err := json.Unmarshal([]byte(payload), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("notebooks data = %s, want %s", e.Data, payload)
			}
		}
	}
}

func TestNotebookProxyForwardsBodyAndQuery(t *testing.T) {
	py, pyURL := newFakePy(t)
	env := newEditEnv(t, pyURL)
	py.set("GET", "/models/"+env.modelID+"/notebooks", 200, `{"notebooks":[]}`)
	py.set("PUT", "/models/"+env.modelID+"/notebooks", 200, `{"updated":true}`)
	body := `{"path":"skill-work/p/part.py","content":"cell\n","baseHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`
	if rec := doEditReq(t, env.mux, "PUT", "/api/v1/models/"+env.modelID+"/notebooks", body); rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if call := py.lastCall(); call.Body != body {
		t.Fatalf("forwarded body = %q, want %q", call.Body, body)
	}
	if rec := doEditReq(t, env.mux, "GET", "/api/v1/models/"+env.modelID+"/notebooks?include=modules", ""); rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if call := py.lastCall(); call.RawQuery != "include=modules" {
		t.Fatalf("forwarded query = %q", call.RawQuery)
	}
}

// An oversized notebook keeps its size error instead of being reported as a
// gateway failure.
func TestNotebookProxyKeepsTheSizeError(t *testing.T) {
	py, pyURL := newFakePy(t)
	env := newEditEnv(t, pyURL)
	py.set("PUT", "/models/"+env.modelID+"/notebooks", 413, `{"detail":"notebook content exceeds the 256 KiB limit"}`)
	rec := doEditReq(t, env.mux, "PUT", "/api/v1/models/"+env.modelID+"/notebooks", `{"path":"skill-work/p/part.py"}`)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	e := decodeEnv(t, rec)
	if e.Code != codeTooLarge {
		t.Fatalf("code = %d, want %d", e.Code, codeTooLarge)
	}
}

func TestNotebookProxyRequiresAuthentication(t *testing.T) {
	srv, _ := setupSecure(t, "s3cret", nil)
	response := do(t, "GET", srv.URL+"/api/v1/models/m_0123456789abcdef/notebooks", "", "")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token must be rejected: %d", response.StatusCode)
	}
	response = do(t, "PUT", srv.URL+"/api/v1/models/m_0123456789abcdef/notebooks", "", "")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token must be rejected: %d", response.StatusCode)
	}
	// An authenticated request reaches the handler instead of the auth gate.
	response = do(t, "GET", srv.URL+"/api/v1/models/m_0123456789abcdef/notebooks", "s3cret", "")
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatal("an authenticated request was rejected")
	}
}
