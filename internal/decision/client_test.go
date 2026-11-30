package decision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const fakeKey = "fake-decision-key"
const systemAnswers = `{"answers":{"pear":{"type":"choice","choice":"yes","confidence":1},"apple":{"type":"choice","choice":"no","confidence":0}}}`
const openAIAnswers = `{"answers":[{"name":"apple","type":"choice","choice":"no","confidence":0},{"name":"pear","type":"choice","choice":"yes","confidence":1}]}`

func sampleInput() Input {
	choices := []Choice{{"yes", "It is"}, {"no", "It is not"}}
	return Input{State: json.RawMessage(`{"fruit":"pear"}`), Questions: []Question{
		{Name: "pear", Instructions: json.RawMessage(`"Is it a pear?"`), Choices: choices},
		{Name: "apple", Instructions: json.RawMessage(`"Is it an apple?"`), Choices: choices},
	}}
}

func TestAskBackends(t *testing.T) {
	for _, tc := range []struct{ name, provider, key, endpoint, model, response string }{
		{"TypeSafe", "typesafe", "TYPESAFE_API_KEY", "https://api.typesafe.ai/v1/systemone", "jev-latest", systemAnswers},
		{"OpenRouter", "openrouter", "OPENROUTER_API_KEY", "https://openrouter.ai/api/v1/systemone", "typesafe/jev-1.13", systemAnswers},
		{"OpenRouter wrapped", "openrouter", "OPENROUTER_API_KEY", "https://openrouter.ai/api/v1/systemone", "typesafe/jev-1.13", `{"result":` + systemAnswers + `}`},
		{"OpenAI", "openai", "OPENAI_API_KEY", "https://api.openai.com/v1/decisions", "gpt-6-luna", openAIAnswers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defaults := NewClient(Config{Provider: tc.provider})
			if defaults.endpoint != tc.endpoint || defaults.model != tc.model {
				t.Fatalf("wrong defaults: %q, %q", defaults.endpoint, defaults.model)
			}
			for _, name := range []string{"OPENAI_API_KEY", "OPENROUTER_API_KEY", "TYPESAFE_API_KEY"} {
				t.Setenv(name, "unselected-"+name)
			}
			t.Setenv(tc.key, fakeKey)
			input := sampleInput()
			endpoint, err := url.Parse(tc.endpoint)
			if err != nil {
				t.Fatal(err)
			}
			route := endpoint.Path + "?test=1"
			wantJSON := `{"model":"test-model","state":{"fruit":"pear"},"questions":{"pear":{"type":"choice","instructions":"Is it a pear?","criteria":{"yes":"It is","no":"It is not"}},"apple":{"type":"choice","instructions":"Is it an apple?","criteria":{"yes":"It is","no":"It is not"}}}}`
			if tc.provider == "openai" {
				wantJSON = `{"model":"test-model","input":"{\"fruit\":\"pear\"}","questions":[{"name":"pear","type":"choice","instructions":"Is it a pear?","choices":[{"value":"yes","description":"It is"},{"value":"no","description":"It is not"}]},{"name":"apple","type":"choice","instructions":"Is it an apple?","choices":[{"value":"yes","description":"It is"},{"value":"no","description":"It is not"}]}]}`
			}
			var wantRequest any
			if err := json.Unmarshal([]byte(wantJSON), &wantRequest); err != nil {
				t.Fatal(err)
			}
			served := make(chan struct{}, 4)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				served <- struct{}{}
				if r.Method != http.MethodPost || r.URL.RequestURI() != route || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected request: %s %s, content-type %q", r.Method, r.URL, r.Header.Get("Content-Type"))
				}
				if got := r.Header.Get("Authorization"); got != "Bearer "+fakeKey {
					t.Error("incorrect authorization")
				}
				if tc.provider == "openrouter" && r.Header.Get("X-Title") != "Neo" {
					t.Error("missing attribution")
				}
				var got any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, wantRequest) {
					t.Errorf("request = %v, want %v; error %v", got, wantRequest, err)
				}
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			client := NewClient(Config{Provider: tc.provider, Model: "test-model", Endpoint: server.URL + route})
			answers, err := client.Ask(t.Context(), input)
			want := map[string]Answer{"pear": {Choice: "yes", Confidence: new(1.0)}, "apple": {Choice: "no", Confidence: new(0.0)}}
			if err != nil || !reflect.DeepEqual(answers, want) || len(served) != 1 {
				t.Fatalf("Ask() = %v, %v; requests = %d", answers, err, len(served))
			}
		})
	}
}

func TestOpenAITextStateUsesPlainInput(t *testing.T) {
	input := sampleInput()
	input.State = json.RawMessage(`"fruit: pear"`)
	checked, err := validateInput(input)
	if err != nil {
		t.Fatal(err)
	}
	body, err := NewClient(Config{Provider: "openai"}).encode(input, checked)
	if err != nil {
		t.Fatal(err)
	}
	var req openAIRequest
	if err := json.Unmarshal(body, &req); err != nil || req.Input != "fruit: pear" {
		t.Fatalf("input = %q, error: %v", req.Input, err)
	}
}

func TestAskDoesNotReturnCredentialInAnswer(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", fakeKey)
	input := sampleInput()
	input.Questions[0].Choices[0].Value = fakeKey
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, strings.Replace(systemAnswers, `"yes"`, `"fake-decision-\u006bey"`, 1))
	}))
	defer server.Close()
	result, err := NewClient(Config{Provider: "typesafe", Endpoint: server.URL}).Ask(t.Context(), input)
	if result != nil || err == nil || !strings.Contains(err.Error(), "contains the API key") || strings.Contains(err.Error(), fakeKey) {
		t.Fatal("the API key must not be returned in the result or error")
	}
}

func TestAskRejectsMissingCredential(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", fakeKey)
	if _, err := NewClient(Config{Provider: "typesafe"}).Ask(t.Context(), sampleInput()); err == nil || !strings.Contains(err.Error(), "TYPESAFE_API_KEY") {
		t.Fatalf("expected missing TypeSafe credential, got %v", err)
	}
}

func TestAskRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*Input)
		message string
	}{
		{"non-object state", func(in *Input) { in.State = json.RawMessage(`[]`) }, "state"},
		{"no questions", func(in *Input) { in.Questions = nil }, "at least one"},
		{"no instructions", func(in *Input) { in.Questions[0].Instructions = nil }, "name and instructions"},
		{"duplicate names", func(in *Input) { in.Questions[1].Name = in.Questions[0].Name }, "duplicate name"},
		{"one choice", func(in *Input) { in.Questions[0].Choices = in.Questions[0].Choices[:1] }, "two choices"},
		{"duplicate values", func(in *Input) { in.Questions[0].Choices[1].Value = in.Questions[0].Choices[0].Value }, "unique value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := sampleInput()
			tc.change(&input)
			_, err := NewClient(Config{}).Ask(t.Context(), input)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Ask(): %v, want %q", err, tc.message)
			}
		})
	}
}

func TestAskRejectsBadResponse(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", fakeKey)
	t.Setenv("OPENAI_API_KEY", fakeKey)
	for _, tc := range []struct {
		name, provider, body, message string
		status                        int
	}{
		{"401", "typesafe", fakeKey, "HTTP 401; check TYPESAFE_API_KEY", 401},
		{"429", "openai", fakeKey, "HTTP 429; rate limit", 429},
		{"redirect", "typesafe", "", "HTTP 307", 307},
		{"malformed", "typesafe", `{"answers":`, "invalid System One", 200},
		{"missing", "typesafe", `{"answers":{}}`, "missing one or more answers", 200},
		{"duplicate object", "typesafe", strings.Replace(systemAnswers, `"apple"`, `"pear"`, 1), "duplicate answers", 200},
		{"duplicate array", "openai", strings.Replace(openAIAnswers, `"apple"`, `"pear"`, 1), "duplicate answers", 200},
		{"unknown name", "typesafe", strings.Replace(systemAnswers, "apple", fakeKey, 1), "unexpected answer name", 200},
		{"invalid option", "typesafe", strings.Replace(systemAnswers, `"yes"`, `"`+fakeKey+`"`, 1), "invalid choice", 200},
		{"missing confidence", "openai", strings.Replace(openAIAnswers, `,"confidence":0`, "", 1), "confidence between 0 and 1", 200},
		{"out-of-range confidence", "typesafe", strings.Replace(systemAnswers, `"confidence":1`, `"confidence":1.1`, 1), "confidence between 0 and 1", 200},
		{"refusal", "openai", strings.Replace(openAIAnswers, `"type":"choice"`, `"type":"refusal"`, 1), "refused", 200},
		{"oversize", "typesafe", strings.Repeat("x", maxBodyBytes+1), "response exceeds", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := make(chan struct{}, 4)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- struct{}{}
				if r.URL.Path != "/" {
					t.Error("followed redirect")
					w.WriteHeader(500)
					return
				}
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			_, err := NewClient(Config{Provider: tc.provider, Endpoint: server.URL}).Ask(t.Context(), sampleInput())
			if err == nil || !strings.Contains(err.Error(), tc.message) || strings.Contains(err.Error(), fakeKey) || len(seen) != 1 {
				t.Fatalf("Ask(): %v, want %q without credentials; requests = %d", err, tc.message, len(seen))
			}
		})
	}
}

func TestAskInterruptsResponseRead(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", fakeKey)
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		want    error
	}{
		{"cancel", 5 * time.Second, context.Canceled}, {"deadline", 250 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				close(started)
				<-r.Context().Done()
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), tc.timeout)
			defer cancel()
			if tc.want == context.Canceled {
				go func() {
					select {
					case <-started:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			_, err := NewClient(Config{Provider: "typesafe", Endpoint: server.URL}).Ask(ctx, sampleInput())
			if !errors.Is(err, tc.want) {
				t.Fatalf("Ask(): %v, want %v", err, tc.want)
			}
		})
	}
}
