// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

package api

import "net/http"

// registerNotebookRoutes exposes the shared project inputs that the model
// wrapper declares as notebook sources. Clients read the declared sources and
// update them with an optimistic base hash; the shared project input stays
// the single source for the next execution.
func (h *handler) registerNotebookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/models/{id}/notebooks", h.notebookGet)
	mux.HandleFunc("PUT /api/v1/models/{id}/notebooks", h.notebookPut)
}

func (h *handler) notebookGet(w http.ResponseWriter, r *http.Request) {
	h.notebookProxy(w, r, http.MethodGet, nil)
}

func (h *handler) notebookPut(w http.ResponseWriter, r *http.Request) {
	body := readBody(w, r)
	if body == nil {
		return
	}
	h.notebookProxy(w, r, http.MethodPut, body)
}

// notebookProxy forwards the notebook endpoints to the editing service of the
// model kind. The query string travels with the request.
func (h *handler) notebookProxy(w http.ResponseWriter, r *http.Request, method string, body []byte) {
	_, cl := h.editClientFor(w, r.PathValue("id"))
	if cl == nil {
		return
	}
	path := "/models/" + r.PathValue("id") + "/notebooks"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	h.scriptProxyDo(w, r, method, path, body, cl.Do)
}
