package decision

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	choiceType = "choice"
	noulType   = "noul"
	scoreType  = "score"
)

// Question uses either the legacy choices array or native System One criteria.
// An omitted type is the legacy Choice form.
type Question struct {
	Name         string          `json:"name"`
	Type         string          `json:"type,omitempty"`
	Instructions json.RawMessage `json:"instructions"`
	Choices      []Choice        `json:"choices,omitempty"`
	Criteria     json.RawMessage `json:"criteria,omitempty"`
}

type Choice struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}

type checkedQuestion struct {
	kind     string
	legacy   bool
	criteria json.RawMessage
	choices  map[string]json.RawMessage
	levels   []json.RawMessage
}

func validateInput(in Input) (map[string]checkedQuestion, error) {
	state := bytes.TrimSpace(in.State)
	if len(state) == 0 || (state[0] != '"' && state[0] != '{') || !json.Valid(state) {
		return nil, errors.New("state must be text or a JSON object")
	}
	if len(in.Questions) == 0 {
		return nil, errors.New("at least one question is required")
	}
	checked := make(map[string]checkedQuestion, len(in.Questions))
	for i, q := range in.Questions {
		if strings.TrimSpace(q.Name) == "" || !description(q.Instructions, false) {
			return nil, fmt.Errorf("questions[%d] needs a name and instructions (nonblank text, object, or array)", i)
		}
		if _, exists := checked[q.Name]; exists {
			return nil, fmt.Errorf("questions[%d] has a duplicate name", i)
		}
		spec, err := checkQuestion(q)
		if err != nil {
			return nil, fmt.Errorf("questions[%d]: %w", i, err)
		}
		checked[q.Name] = spec
	}
	return checked, nil
}

func checkQuestion(q Question) (checkedQuestion, error) {
	spec := checkedQuestion{kind: q.Type, legacy: q.Type == "", criteria: q.Criteria}
	if spec.legacy {
		spec.kind = choiceType
	}
	if q.Choices != nil && spec.kind != choiceType {
		return spec, errors.New("choices are only allowed for choice questions")
	}
	switch spec.kind {
	case choiceType:
		if len(q.Criteria) != 0 {
			if spec.legacy || q.Choices != nil {
				return spec, errors.New("choice criteria require explicit type choice and no choices array")
			}
			var err error
			spec.choices, err = criteriaObject(q.Criteria)
			if err != nil {
				return spec, err
			}
		} else {
			spec.choices = make(map[string]json.RawMessage, len(q.Choices))
			for i, option := range q.Choices {
				if _, exists := spec.choices[option.Value]; exists || strings.TrimSpace(option.Value) == "" || strings.TrimSpace(option.Description) == "" {
					return spec, fmt.Errorf("choices[%d] needs a unique value and a description", i)
				}
				spec.choices[option.Value], _ = json.Marshal(option.Description)
			}
			spec.criteria, _ = json.Marshal(spec.choices)
		}
		if len(spec.choices) < 2 || len(spec.choices) > 255 {
			return spec, errors.New("choice needs at least two choices and at most 255")
		}
	case noulType:
		if len(q.Criteria) != 0 {
			entries, err := criteriaObject(q.Criteria)
			if err != nil {
				return spec, err
			}
			for k := range entries {
				if k != "true" && k != "false" {
					return spec, errors.New("noul criteria only accept true and false fields")
				}
			}
		}
	case scoreType:
		if json.Unmarshal(q.Criteria, &spec.levels) != nil || len(spec.levels) < 2 || len(spec.levels) > 10 {
			return spec, errors.New("score criteria must be an ordered array of 2 to 10 descriptions")
		}
		for _, level := range spec.levels {
			if !description(level, false) {
				return spec, errors.New("score levels must be nonblank text, objects, or arrays")
			}
		}
	default:
		return spec, errors.New("unknown question type; use choice, noul, or score")
	}
	return spec, nil
}

func criteriaObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var entries map[string]json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, errors.New("criteria must be an object")
	}
	for k, value := range entries {
		if strings.TrimSpace(k) == "" || !description(value, true) {
			return nil, errors.New("criteria need nonblank keys and text, object, array, or null descriptions")
		}
	}
	return entries, nil
}

func description(raw json.RawMessage, nullable bool) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || !json.Valid(raw) {
		return false
	}
	switch raw[0] {
	case '{', '[':
		return true
	case '"':
		var text string
		return json.Unmarshal(raw, &text) == nil && strings.TrimSpace(text) != ""
	default:
		return nullable && bytes.Equal(raw, []byte("null"))
	}
}
