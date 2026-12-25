// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The notebook source API exposes the shared project input files that the
// current wrapper declares. The declaration is the only authority: a path the
// wrapper does not declare is not a notebook of this model. The project input
// root of the model limits every accepted path, so a request can never reach
// another project's files.

// The notebook content limit stays below the request body limit, so an
// oversized source reaches the explicit size error instead of the generic
// request limit.
const notebookContentLimit = 256 << 10

var notebookProjectPattern = regexp.MustCompile(`^p_[a-zA-Z0-9]+$`)
var notebookDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// notebookSource is the resolved declaration of one model: the notebooks the
// current wrapper declares, the shared project input root they live in, and
// the local module scope next to them.
type notebookSource struct {
	adapter  string
	reuse    string
	origin   string
	project  string
	root     string
	scope    string
	declared []string
}

// notebookFile is one readable project input file of the declaration.
type notebookFile struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Bytes    int    `json:"bytes"`
	Content  string `json:"content"`
	Declared bool   `json:"declared"`
}

// notebookSource resolves the declaration of the current wrapper. The staged
// script wins over the current script, so an uncommitted wrapper edit changes
// the declaration the clients see.
func (o *operation) notebookSource(staged *staging) (*notebookSource, error) {
	script := staged.current()
	if script == nil {
		return nil, failure(404, "no script for model")
	}
	policy, err := notebookDeclaration(*script)
	if err != nil {
		return nil, failure(422, err.Error())
	}
	if policy == nil {
		return nil, failure(404, "model declares no notebooks")
	}
	project, err := o.notebookProject()
	if err != nil {
		return nil, err
	}
	root := "skill-work/" + project
	source := &notebookSource{adapter: policy.Adapter, reuse: policy.Reuse,
		origin: "script", project: project, root: root, declared: policy.Notebooks}
	if staged.Cursor >= 0 {
		source.origin = "staging"
	}
	for _, name := range policy.Notebooks {
		if !strings.HasPrefix(name, root+"/") {
			return nil, failure(422, "declared notebook is outside the model project input root: "+name)
		}
	}
	source.scope = notebookScope(policy.Notebooks, root)
	return source, nil
}

// notebookProject reads the project that owns the model. The captured inputs
// use the same owner, so the accepted paths stay inside it.
func (o *operation) notebookProject() (string, error) {
	data, err := o.read(o.key("model.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", failure(404, "model metadata not found")
		}
		return "", err
	}
	var owner struct {
		ProjectID string `json:"projectId"`
	}
	if err = json.Unmarshal(data, &owner); err != nil {
		return "", failure(422, "invalid model metadata")
	}
	if !notebookProjectPattern.MatchString(owner.ProjectID) {
		return "", failure(404, "model has no project input root")
	}
	return owner.ProjectID, nil
}

// notebookScope is the deepest common directory of the declared notebooks,
// never above the shared project input root. Local modules next to the
// notebooks live inside this scope; the reserved marimo state directories do
// not.
func notebookScope(declared []string, root string) string {
	common := strings.Split(path.Dir(declared[0]), "/")
	for _, name := range declared[1:] {
		other := strings.Split(path.Dir(name), "/")
		limit := len(common)
		if len(other) < limit {
			limit = len(other)
		}
		shared := 0
		for shared < limit && common[shared] == other[shared] {
			shared++
		}
		common = common[:shared]
	}
	scope := strings.Join(common, "/")
	if scope == "" || scope == "." || !strings.HasPrefix(scope, root+"/") {
		return root
	}
	return scope
}

// validate rejects every path that is not a Python source file of the model's
// own project input root. It never resolves a path outside that root.
func (s *notebookSource) validate(target string) error {
	if target == "" || len(target) > 400 || strings.ContainsAny(target, "\\\x00") || path.Clean(target) != target || strings.HasPrefix(target, "/") {
		return errors.New("invalid notebook path")
	}
	if !strings.HasPrefix(target, s.root+"/") {
		return errors.New("notebook path is outside the model project input root: " + target)
	}
	for _, part := range strings.Split(target, "/") {
		if part == "__marimo__" {
			return errors.New("notebook path uses a reserved marimo directory: " + target)
		}
	}
	if path.Ext(target) != ".py" {
		return errors.New("notebook path must be a Python source file: " + target)
	}
	return nil
}

// declares reports whether the wrapper declared this exact path.
func (s *notebookSource) declares(target string) bool {
	for _, name := range s.declared {
		if name == target {
			return true
		}
	}
	return false
}

// inScope reports whether the path is a local module next to the declared
// notebooks. Those modules are the files the incremental adapter tracks per
// cell, so they are editable inside the same bounded scope.
func (s *notebookSource) inScope(target string) bool {
	return strings.HasPrefix(target, s.scope+"/")
}

// files reads the declared notebooks and, on request, the local modules of the
// scope from the captured project inputs.
func (s *notebookSource) files(inputs map[string]string, withModules bool) ([]notebookFile, []notebookFile, error) {
	notebooks := []notebookFile{}
	for _, name := range s.declared {
		file, err := notebookFileOf(name, inputs, true)
		if err != nil {
			return nil, nil, err
		}
		notebooks = append(notebooks, file)
	}
	modules := []notebookFile{}
	if withModules {
		for name := range inputs {
			if s.declares(name) || !s.inScope(name) || s.validate(name) != nil {
				continue
			}
			file, err := notebookFileOf(name, inputs, false)
			if err != nil {
				return nil, nil, err
			}
			modules = append(modules, file)
		}
		sort.Slice(modules, func(i, j int) bool { return modules[i].Path < modules[j].Path })
	}
	return notebooks, modules, nil
}

// notebookFileOf decodes one captured project input. A declared notebook that
// the project inputs do not carry is an error, not an empty file.
func notebookFileOf(name string, inputs map[string]string, declared bool) (notebookFile, error) {
	encoded, ok := inputs[name]
	if !ok {
		return notebookFile{}, failure(404, "notebook file is missing from the project inputs: "+name)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return notebookFile{}, failure(422, "invalid project input encoding: "+name)
	}
	if !utf8.Valid(raw) {
		return notebookFile{}, failure(422, "notebook source is not valid UTF-8: "+name)
	}
	return notebookFile{Path: name, SHA256: digest(raw), Bytes: len(raw), Content: string(raw), Declared: declared}, nil
}

// notebookList answers with the declared notebooks of the current wrapper and
// the metadata of their declaration.
func (o *operation) notebookList(staged *staging) (any, error) {
	source, err := o.notebookSource(staged)
	if err != nil {
		return nil, err
	}
	inputs, err := o.inputs()
	if err != nil {
		return nil, err
	}
	withModules := o.query.Get("include") == "modules"
	notebooks, modules, err := source.files(inputs, withModules)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"modelId": o.model, "adapter": source.adapter, "reuse": source.reuse,
		"origin": source.origin, "project": source.project, "scope": source.scope, "notebooks": notebooks}
	if withModules {
		result["modules"] = modules
	}
	return result, nil
}

// notebookUpdate writes one declared notebook, or one local module of the
// declared scope, back into the shared project input. The optimistic base hash
// keeps a concurrent edit from overwriting newer content.
func (o *operation) notebookUpdate(staged *staging, body []byte) (any, error) {
	var in struct {
		Path     *string `json:"path"`
		Content  *string `json:"content"`
		BaseHash *string `json:"baseHash"`
	}
	if err := decodeBody(body, &in); err != nil {
		return nil, err
	}
	if in.Path == nil || in.Content == nil || in.BaseHash == nil {
		return nil, failure(422, "path, content and baseHash are required")
	}
	source, err := o.notebookSource(staged)
	if err != nil {
		return nil, err
	}
	if err = source.validate(*in.Path); err != nil {
		return nil, failure(422, err.Error())
	}
	if !source.declares(*in.Path) && !source.inScope(*in.Path) {
		return nil, failure(422, "notebook path is not declared by the model wrapper: "+*in.Path)
	}
	if !notebookDigestPattern.MatchString(*in.BaseHash) {
		return nil, failure(422, "baseHash must be a lowercase SHA-256 digest")
	}
	if len(*in.Content) > notebookContentLimit {
		return nil, failure(413, "notebook content exceeds the 256 KiB limit")
	}
	inputs, err := o.inputs()
	if err != nil {
		return nil, err
	}
	current, ok := inputs[*in.Path]
	if !ok {
		return nil, failure(404, "notebook file is missing from the project inputs: "+*in.Path)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(current)
	if err != nil {
		return nil, failure(422, "invalid project input encoding: "+*in.Path)
	}
	if digest(raw) != *in.BaseHash {
		return nil, failure(409, "notebook content changed; refresh before editing")
	}
	content := []byte(*in.Content)
	// The write lands in the shared project input, so the next execution reads
	// it and the incremental adapter invalidates only the affected cells.
	if err = o.publish(map[string][]byte{*in.Path: content}); err != nil {
		return nil, err
	}
	return map[string]any{"modelId": o.model, "path": *in.Path, "sha256": digest(content),
		"bytes": len(content), "declared": source.declares(*in.Path), "updated": true}, nil
}
