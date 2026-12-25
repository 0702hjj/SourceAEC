// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ifcviewer/server/internal/artifact"
)

// The notebook source API reads and writes the shared project inputs that the
// current wrapper declares. The declaration is the authority: a declared
// notebook that the project inputs do not carry is an error, and a path
// outside the model's own project input root is refused.

const notebookProject = "p_notebook"

const notebookDeclaringWrapper = `# /// script
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v2"
# notebooks = ["skill-work/p_notebook/part.py"]
# reuse = "declared"
# ///
PARAMS = {}
`

// notebookInputExecutor records the project inputs of the last execution, so a
// test can prove that an update reaches the next run.
type notebookInputExecutor struct{ inputs map[string]string }

func (e *notebookInputExecutor) Run(ctx context.Context, text, kind string) (Product, error) {
	e.inputs, _ = ctx.Value(inputContextKey{}).(map[string]string)
	return Product{Data: fixtureIFC("notebook"), Environment: "fixture"}, nil
}

func notebookService(t *testing.T) (*Service, *notebookInputExecutor) {
	t.Helper()
	if os.Getenv("VIEWER_PG_DSN") == "" {
		t.Skip("VIEWER_PG_DSN not set")
	}
	root := t.TempDir()
	if err := artifact.Open(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = artifact.Close(root) })
	files := map[string]string{
		"uploads/" + testModel + ".ifc":              string(fixtureIFC("initial")),
		"models/" + testModel + "/model.json":        `{"projectId":"p_notebook"}`,
		"skill-work/p_notebook/part.py":              "cell one\n",
		"skill-work/p_notebook/dims.py":              "WIDTH = 20.0\n",
		"skill-work/p_notebook/notes.txt":            "not a source file\n",
		"skill-work/p_other/part.py":                 "another project\n",
		"skill-work/p_notebook/__marimo__/state.pkl": "untrusted cache\n",
	}
	for name, content := range files {
		if err := artifact.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	executor := &notebookInputExecutor{}
	service := New(root, "ifc")
	service.Executor = executor
	return service, executor
}

func notebookFiles(t *testing.T, result map[string]any) []map[string]any {
	t.Helper()
	files, ok := result["notebooks"].([]notebookFile)
	if !ok {
		t.Fatalf("notebooks missing from result: %v", result)
	}
	out := make([]map[string]any, 0, len(files))
	for _, file := range files {
		out = append(out, map[string]any{"path": file.Path, "sha256": file.SHA256, "content": file.Content, "declared": file.Declared})
	}
	return out
}

func notebookStatus(t *testing.T, err error) int {
	t.Helper()
	var domain *Error
	if !errors.As(err, &domain) {
		t.Fatalf("expected a domain error, got %v", err)
	}
	return domain.Status
}

func TestNotebookSourceReadsDeclaredNotebooks(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	result := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	if result["adapter"] != "simplecadapi-v2" || result["reuse"] != "declared" {
		t.Fatal(result)
	}
	if result["origin"] != "staging" || result["project"] != notebookProject || result["scope"] != "skill-work/p_notebook" {
		t.Fatal(result)
	}
	files := notebookFiles(t, result)
	if len(files) != 1 {
		t.Fatal(files)
	}
	if files[0]["path"] != "skill-work/p_notebook/part.py" || files[0]["content"] != "cell one\n" {
		t.Fatal(files)
	}
	if files[0]["sha256"] != digest([]byte("cell one\n")) || files[0]["declared"] != true {
		t.Fatal(files)
	}
	if _, present := result["modules"]; present {
		t.Fatal("modules were returned without an explicit request")
	}
}

func TestNotebookSourceListsLocalModulesOnRequest(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	result, err := s.Do(context.Background(), "GET", "/models/"+testModel+"/notebooks?include=modules", nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := result.(map[string]any)
	modules, ok := listed["modules"].([]notebookFile)
	if !ok || len(modules) != 1 {
		t.Fatalf("unexpected module list: %v", listed["modules"])
	}
	if modules[0].Path != "skill-work/p_notebook/dims.py" || modules[0].Content != "WIDTH = 20.0\n" {
		t.Fatal(modules)
	}
	if modules[0].Declared {
		t.Fatal("a local module was reported as declared")
	}
}

// The staged wrapper wins over the current script, and the answer tells the
// client which of the two it describes.
func TestNotebookSourcePrefersTheStagedDeclaration(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	other := strings.Replace(notebookDeclaringWrapper, "skill-work/p_notebook/part.py", "skill-work/p_notebook/other.py", 1)
	if err := artifact.WriteFile(filepath.Join(s.Root, "skill-work", notebookProject, "other.py"), []byte("other cell\n"), 0644); err != nil {
		t.Fatal(err)
	}
	invoke(t, s, "PUT", "script", map[string]any{"script": other})
	staged := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	if staged["origin"] != "staging" {
		t.Fatal(staged)
	}
	files := notebookFiles(t, staged)
	if len(files) != 1 || files[0]["path"] != "skill-work/p_notebook/other.py" {
		t.Fatal(files)
	}
	invoke(t, s, "POST", "script/save", map[string]any{"note": "notebook"})
	saved := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	if saved["origin"] != "script" {
		t.Fatal(saved)
	}
	files = notebookFiles(t, saved)
	if len(files) != 1 || files[0]["path"] != "skill-work/p_notebook/other.py" {
		t.Fatal(files)
	}
}

// An update reaches the shared project input, so the next execution reads the
// new content instead of the old one.
func TestNotebookSourceUpdateReachesTheNextRun(t *testing.T) {
	s, executor := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	before := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	hash := notebookFiles(t, before)[0]["sha256"].(string)
	updated := invoke(t, s, "PUT", "notebooks", map[string]any{
		"path": "skill-work/p_notebook/part.py", "content": "cell two\n", "baseHash": hash}).(map[string]any)
	if updated["sha256"] != digest([]byte("cell two\n")) || updated["updated"] != true {
		t.Fatal(updated)
	}
	after := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	if notebookFiles(t, after)[0]["content"] != "cell two\n" {
		t.Fatal(after)
	}
	invoke(t, s, "POST", "script/run", nil)
	encoded := executor.inputs["skill-work/p_notebook/part.py"]
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "cell two\n" {
		t.Fatalf("the run did not use the updated notebook: %v", executor.inputs)
	}
	// The model keeps archiving the inputs it used; the shared input stays the
	// single source of the next run.
	archived, err := artifact.ReadFile(filepath.Join(s.Root, "models", testModel, "current.inputs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]string
	if err = json.Unmarshal(archived, &recorded); err != nil {
		t.Fatal(err)
	}
	stored, err := base64.StdEncoding.DecodeString(recorded["skill-work/p_notebook/part.py"])
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != "cell two\n" {
		t.Fatal("the archived inputs do not describe the executed notebook")
	}
}

// The incremental adapter keeps its cache package across a notebook edit, so
// only the cells the external SDK depends on are invalidated.
func TestNotebookSourceUpdateKeepsTheIncrementalIdentity(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	policy, err := notebookDeclaration(notebookDeclaringWrapper)
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string]string{
		"skill-work/p_notebook/part.py": base64.StdEncoding.EncodeToString([]byte("cell one\n")),
		"skill-work/p_notebook/dims.py": base64.StdEncoding.EncodeToString([]byte("WIDTH = 20.0\n")),
	}
	before, _, err := policy.compatibility(notebookDeclaringWrapper, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	inputs["skill-work/p_notebook/part.py"] = base64.StdEncoding.EncodeToString([]byte("cell two\n"))
	after, _, err := policy.compatibility(notebookDeclaringWrapper, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("a notebook edit invalidated the whole cache package")
	}
}

func TestNotebookSourceRejectsAStaleBaseHash(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	_, err := s.Do(context.Background(), "PUT", "/models/"+testModel+"/notebooks", jsonBytes(map[string]any{
		"path": "skill-work/p_notebook/part.py", "content": "cell two\n", "baseHash": strings.Repeat("0", 64)}))
	if status := notebookStatus(t, err); status != 409 {
		t.Fatal(status, err)
	}
	current := invoke(t, s, "GET", "notebooks", nil).(map[string]any)
	if notebookFiles(t, current)[0]["content"] != "cell one\n" {
		t.Fatal("the rejected update changed the notebook")
	}
}

func TestNotebookSourceRejectsUndeclaredAndOutOfScopePaths(t *testing.T) {
	s, _ := notebookService(t)
	declared := strings.Replace(notebookDeclaringWrapper, "skill-work/p_notebook/part.py", "skill-work/p_notebook/nested/part.py", 1)
	invoke(t, s, "PUT", "script", map[string]any{"script": declared})
	hash := strings.Repeat("0", 64)
	cases := []struct {
		name   string
		path   string
		status int
	}{
		{"another project", "skill-work/p_other/part.py", 422},
		{"outside the project root", "plans/p_notebook/part.py", 422},
		{"parent traversal", "skill-work/p_notebook/../p_other/part.py", 422},
		{"absolute path", "/etc/passwd", 422},
		{"reserved marimo directory", "skill-work/p_notebook/__marimo__/state.pkl", 422},
		{"not a source file", "skill-work/p_notebook/notes.txt", 422},
		{"declared root but not declared", "skill-work/p_notebook/dims.py", 422},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Do(context.Background(), "PUT", "/models/"+testModel+"/notebooks", jsonBytes(map[string]any{
				"path": tc.path, "content": "x\n", "baseHash": hash}))
			if status := notebookStatus(t, err); status != tc.status {
				t.Fatal(status, err)
			}
		})
	}
}

func TestNotebookSourceRejectsMissingFilesAndOversizedContent(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	hash := strings.Repeat("0", 64)
	_, err := s.Do(context.Background(), "PUT", "/models/"+testModel+"/notebooks", jsonBytes(map[string]any{
		"path": "skill-work/p_notebook/absent.py", "content": "x\n", "baseHash": hash}))
	if status := notebookStatus(t, err); status != 404 {
		t.Fatal(status, err)
	}
	_, err = s.Do(context.Background(), "PUT", "/models/"+testModel+"/notebooks", jsonBytes(map[string]any{
		"path": "skill-work/p_notebook/part.py", "content": strings.Repeat("x", notebookContentLimit+1), "baseHash": hash}))
	if status := notebookStatus(t, err); status != 413 {
		t.Fatal(status, err)
	}
	_, err = s.Do(context.Background(), "PUT", "/models/"+testModel+"/notebooks", jsonBytes(map[string]any{
		"path": "skill-work/p_notebook/part.py", "content": "x\n"}))
	if status := notebookStatus(t, err); status != 422 {
		t.Fatal(status, err)
	}
}

// A declared notebook that the project inputs do not carry is an explicit
// error, not an empty file.
func TestNotebookSourceReportsMissingDeclaredNotebook(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": notebookDeclaringWrapper})
	if err := artifact.Remove(filepath.Join(s.Root, "skill-work", notebookProject, "part.py")); err != nil {
		t.Fatal(err)
	}
	_, err := s.Do(context.Background(), "GET", "/models/"+testModel+"/notebooks", nil)
	if status := notebookStatus(t, err); status != 404 {
		t.Fatal(status, err)
	}
	if !strings.Contains(err.Error(), "skill-work/p_notebook/part.py") {
		t.Fatal(err)
	}
}

func TestNotebookSourceNeedsADeclaration(t *testing.T) {
	s, _ := notebookService(t)
	invoke(t, s, "PUT", "script", map[string]any{"script": "PARAMS = {}\n"})
	_, err := s.Do(context.Background(), "GET", "/models/"+testModel+"/notebooks", nil)
	if status := notebookStatus(t, err); status != 404 {
		t.Fatal(status, err)
	}
}

// A declaration that points at another project's files is refused: the model
// may only reach the inputs of its own project.
func TestNotebookSourceRejectsCrossProjectDeclarations(t *testing.T) {
	s, _ := notebookService(t)
	crossed := strings.Replace(notebookDeclaringWrapper, "skill-work/p_notebook/part.py", "skill-work/p_other/part.py", 1)
	invoke(t, s, "PUT", "script", map[string]any{"script": crossed})
	_, err := s.Do(context.Background(), "GET", "/models/"+testModel+"/notebooks", nil)
	if status := notebookStatus(t, err); status != 422 {
		t.Fatal(status, err)
	}
}
