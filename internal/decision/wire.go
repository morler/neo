package decision

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
)

type systemOneRequest struct {
	Model     string                       `json:"model"`
	State     json.RawMessage              `json:"state"`
	Questions map[string]systemOneQuestion `json:"questions"`
}

type systemOneQuestion struct {
	Type         string          `json:"type"`
	Instructions json.RawMessage `json:"instructions"`
	Criteria     json.RawMessage `json:"criteria,omitempty"`
}

type openAIRequest struct {
	Model     string           `json:"model"`
	Input     string           `json:"input"`
	Questions []openAIQuestion `json:"questions"`
}

type openAIQuestion struct {
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Instructions json.RawMessage `json:"instructions"`
	Choices      []openAIChoice  `json:"choices,omitempty"`
	Levels       []openAILevel   `json:"levels,omitempty"`
}

type openAIChoice struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

type openAILevel struct {
	Label string `json:"label"`
}

func (c *Client) encode(input Input, checked map[string]checkedQuestion) ([]byte, error) {
	if c.provider == "openai" {
		return c.encodeOpenAI(input, checked)
	}
	questions := make(map[string]systemOneQuestion, len(input.Questions))
	for _, q := range input.Questions {
		spec := checked[q.Name]
		questions[q.Name] = systemOneQuestion{Type: spec.kind, Instructions: q.Instructions, Criteria: spec.criteria}
	}
	return json.Marshal(systemOneRequest{Model: c.model, State: input.State, Questions: questions})
}

func (c *Client) encodeOpenAI(input Input, checked map[string]checkedQuestion) ([]byte, error) {
	state := bytes.TrimSpace(input.State)
	text := string(state)
	if state[0] == '"' {
		if err := json.Unmarshal(state, &text); err != nil {
			return nil, errors.New("invalid decision state text")
		}
	}
	if len(input.Questions) > 400 {
		return nil, errors.New("decision model openai: at most 400 questions are supported")
	}
	questions := make([]openAIQuestion, 0, len(input.Questions))
	for i, q := range input.Questions {
		wire, err := toOpenAIQuestion(q, checked[q.Name])
		if err != nil {
			return nil, fmt.Errorf("decision model openai: questions[%d]: %w", i, err)
		}
		questions = append(questions, wire)
	}
	return json.Marshal(openAIRequest{Model: c.model, Input: text, Questions: questions})
}

func toOpenAIQuestion(q Question, spec checkedQuestion) (openAIQuestion, error) {
	wire := openAIQuestion{Name: q.Name, Type: spec.kind, Instructions: q.Instructions}
	switch raw := bytes.TrimSpace(q.Instructions); raw[0] {
	case '{':
		// OpenAI represents structured instructions as an input_json part.
		wire.Instructions, _ = json.Marshal([]struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}{{"input_json", raw}})
	case '[':
		return wire, errors.New("array instructions are not supported; use text or a JSON object")
	}
	switch spec.kind {
	case noulType:
		if len(spec.criteria) != 0 {
			return wire, errors.New("noul criteria are not supported; include the rubric in instructions")
		}
		wire.Type = "predicate"
	case scoreType:
		for _, level := range spec.levels {
			label, ok := jsonText(level)
			if !ok {
				return wire, errors.New("structured score levels are not supported; use text descriptions")
			}
			wire.Levels = append(wire.Levels, openAILevel{Label: label})
		}
	case choiceType:
		if len(q.Choices) != 0 {
			for _, option := range q.Choices {
				wire.Choices = append(wire.Choices, openAIChoice(option))
			}
			return wire, nil
		}
		// A native criteria map has no order. Give it a stable wire order.
		values := make([]string, 0, len(spec.choices))
		for value := range spec.choices {
			values = append(values, value)
		}
		sort.Strings(values)
		for _, value := range values {
			text, ok := jsonText(spec.choices[value])
			if !ok && !bytes.Equal(bytes.TrimSpace(spec.choices[value]), []byte("null")) {
				return wire, errors.New("structured choice descriptions are not supported; use text or null")
			}
			wire.Choices = append(wire.Choices, openAIChoice{Value: value, Description: text})
		}
	}
	return wire, nil
}

func jsonText(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	var text string
	ok := len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &text) == nil
	return text, ok
}

type wireAnswer struct {
	Type          string                     `json:"type"`
	Name          string                     `json:"name"`
	Choice        string                     `json:"choice"`
	Confidence    *float64                   `json:"confidence"`
	Noul          *float64                   `json:"noul"`
	Probability   *float64                   `json:"probability"`
	Score         *float64                   `json:"score"`
	Legend        map[string]json.RawMessage `json:"legend"`
	Probabilities json.RawMessage            `json:"probabilities"`
}

// Standardize an OpenAI answer's structural differences without changing its numbers.
func normalizeOpenAI(a wireAnswer) (wireAnswer, error) {
	switch a.Type {
	case "predicate":
		a.Type, a.Noul = noulType, a.Probability
	case noulType:
		return a, errors.New("decision response has an unexpected answer type")
	case scoreType:
		if len(a.Probabilities) == 0 {
			return a, nil
		}
		var entries []struct {
			Value       json.RawMessage `json:"value"`
			Label       json.RawMessage `json:"label"`
			Probability *float64        `json:"probability"`
		}
		if err := json.Unmarshal(a.Probabilities, &entries); err != nil || entries == nil {
			return a, errInvalidDistribution
		}
		probs := make(map[string]*float64, len(entries))
		a.Legend = make(map[string]json.RawMessage, len(entries))
		for _, entry := range entries {
			var index *int
			if json.Unmarshal(entry.Value, &index) != nil || index == nil {
				return a, errInvalidDistribution
			}
			key := strconv.Itoa(*index)
			if _, ok := jsonText(entry.Label); !ok {
				return a, errInvalidDistribution
			}
			if _, exists := probs[key]; exists {
				return a, errInvalidDistribution
			}
			probs[key] = entry.Probability
			a.Legend[key] = entry.Label
		}
		a.Probabilities, _ = json.Marshal(probs)
	}
	return a, nil
}

type answerMap map[string]wireAnswer

// UnmarshalJSON checks keys before insertion: decoding directly into a map
// silently replaces duplicate answers.
func (a *answerMap) UnmarshalJSON(data []byte) error {
	if *a != nil {
		return errDuplicateAnswer
	}
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return errors.New("invalid decision answers object")
	}
	answers := make(answerMap)
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return errors.New("invalid decision answer name")
		}
		if _, exists := answers[name]; exists {
			return errDuplicateAnswer
		}
		var answer wireAnswer
		if err := d.Decode(&answer); err != nil {
			return errors.New("invalid decision answer")
		}
		answers[name] = answer
	}
	*a = answers
	return nil
}

var errDuplicateAnswer = errors.New("decision response has duplicate answers")

func (c *Client) decode(data []byte) (map[string]wireAnswer, error) {
	if c.provider == "openai" {
		var response struct{ Answers []wireAnswer }
		if err := json.Unmarshal(data, &response); err != nil {
			return nil, errors.New("invalid Decisions API response")
		}
		answers := make(map[string]wireAnswer, len(response.Answers))
		for _, a := range response.Answers {
			if _, exists := answers[a.Name]; exists {
				return nil, errDuplicateAnswer
			}
			normalized, err := normalizeOpenAI(a)
			if err != nil {
				return nil, err
			}
			answers[a.Name] = normalized
		}
		return answers, nil
	}
	var response struct {
		Answers answerMap
		Result  struct{ Answers answerMap }
	}
	if err := json.Unmarshal(data, &response); err != nil {
		if errors.Is(err, errDuplicateAnswer) {
			return nil, err
		}
		return nil, errors.New("invalid System One response")
	}
	if c.provider == "openrouter" && response.Answers == nil {
		return response.Result.Answers, nil
	}
	return response.Answers, nil
}
