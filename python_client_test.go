package notes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	client "github.com/localitas/localitas-go"
)

// A Python block sees each registered variable that holds a value as the
// JSON of that value; one with none is left out.
func TestPythonVariables(t *testing.T) {
	registry := NewVariableRegistry()
	registry.Variables["n"] = &Variable{Name: "n", Value: 42}
	registry.Variables["rows"] = &Variable{Name: "rows", Value: []map[string]string{{"a": "<b>"}}}
	registry.Variables["schema_only"] = &Variable{Name: "schema_only"}
	vars, err := pythonVariables(registry)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(client.ShellExecuteRequest{Code: "print(n)", Variables: vars})
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"code\":\"print(n)\",\"variables\":{\"n\":42,\"rows\":[{\"a\":\"\\u003cb\\u003e\"}]}}"; string(body) != want {
		t.Errorf("request body:\n got %s\nwant %s", body, want)
	}
}

// A person's code runs in core's shell as that person, with the identity
// core forwarded with their request; the app's own token is not used.
func TestPythonRunner_RunsAPersonsCodeAsThem(t *testing.T) {
	bearers := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearers <- r.Header.Get("Authorization")
		json.NewEncoder(w).Encode(pythonExecResponse{Output: "ok"})
	}))
	defer srv.Close()

	runner := NewPythonRunner(srv.URL, "lt_app")
	if _, err := runner.Execute(AsPerson(context.Background(), "alices-identity"), "print(1)", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := <-bearers; got != "Bearer alices-identity" {
		t.Fatalf("a person's code ran in core's shell with %q, want as the person", got)
	}
}

func TestPythonRunner_Execute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/execute" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}

		body, _ := io.ReadAll(r.Body)
		if want := `{"code":"print('hello')","variables":{"x":42}}`; string(body) != want {
			t.Errorf("request body:\n got %s\nwant %s", body, want)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(pythonExecResponse{Output: "hello"})
	}))
	defer srv.Close()

	runner := NewPythonRunner(srv.URL, "")
	output, err := runner.Execute(context.Background(), "print('hello')", map[string]json.RawMessage{"x": json.RawMessage(`42`)}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if output != "hello" {
		t.Errorf("expected 'hello', got %q", output)
	}
}

func TestPythonRunner_ExecuteError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(pythonExecResponse{Error: "name 'x' is not defined"})
	}))
	defer srv.Close()

	runner := NewPythonRunner(srv.URL, "")
	_, err := runner.Execute(context.Background(), "print(x)", nil, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Error() != "name 'x' is not defined" {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestPythonRunner_Unavailable(t *testing.T) {
	runner := NewPythonRunner("http://localhost:1", "")
	_, err := runner.Execute(context.Background(), "print(1)", nil, nil)
	if err == nil {
		t.Fatal("expected error for unavailable server")
	}
}

func TestPythonRunner_WithRequirements(t *testing.T) {
	var receivedReqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req client.ShellExecuteRequest
		json.NewDecoder(r.Body).Decode(&req)
		receivedReqs = req.Requirements
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(pythonExecResponse{Output: "ok"})
	}))
	defer srv.Close()

	runner := NewPythonRunner(srv.URL, "")
	runner.Execute(context.Background(), "import requests", nil, []string{"requests", "beautifulsoup4"})

	if len(receivedReqs) != 2 {
		t.Fatalf("expected 2 requirements, got %d", len(receivedReqs))
	}
	if receivedReqs[0] != "requests" {
		t.Errorf("expected 'requests', got %q", receivedReqs[0])
	}
}
