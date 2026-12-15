package notes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	client "github.com/localitas/localitas-go"
)

type PythonRunner struct {
	baseURL string
	token   string
	// httpClient is created once with the runner (which is long-lived, built once
	// at startup) and reused for every Execute, instead of a fresh client per run.
	httpClient *http.Client
}

func NewPythonRunner(baseURL, token string) *PythonRunner {
	return &PythonRunner{
		baseURL:    baseURL,
		token:      token,
		httpClient: &http.Client{Timeout: 120 * time.Second},
	}
}

type asPersonKey struct{}

// AsPerson is ctx of a person's request: identity, which core forwarded
// with it, is what their code runs in core's shell as.
func AsPerson(ctx context.Context, identity string) context.Context {
	return context.WithValue(ctx, asPersonKey{}, identity)
}

// bearer is who code run at ctx runs as: the person whose request it is
// (AsPerson), else the app.
func (p *PythonRunner) bearer(ctx context.Context) string {
	if identity, ok := ctx.Value(asPersonKey{}).(string); ok && identity != "" {
		return identity
	}
	return p.token
}

type pythonExecResponse struct {
	Output string `json:"output"`
	Error  string `json:"error,omitempty"`
}

// Execute runs code in core's shell with each variable bound to its JSON
// value.
func (p *PythonRunner) Execute(ctx context.Context, code string, variables map[string]json.RawMessage, requirements []string) (string, error) {
	body, err := json.Marshal(client.ShellExecuteRequest{
		Code:         code,
		Variables:    variables,
		Requirements: requirements,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/execute", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer := p.bearer(ctx); bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("python runner unavailable: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		var errResp pythonExecResponse
		json.Unmarshal(respBody, &errResp)
		if errResp.Error != "" {
			return "", fmt.Errorf("%s", errResp.Error)
		}
		return "", fmt.Errorf("python execution failed: %s", string(respBody))
	}

	var result pythonExecResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", err
	}
	return result.Output, nil
}
