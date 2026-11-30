package decision

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Answer preserves the legacy Choice JSON shape and includes a type for new
// forms. Pointers distinguish a valid zero from a field that does not apply.
type Answer struct {
	Type          string                     `json:"type,omitempty"`
	Choice        string                     `json:"choice,omitempty"`
	Confidence    *float64                   `json:"confidence,omitempty"`
	Noul          *float64                   `json:"noul,omitempty"`
	Score         *float64                   `json:"score,omitempty"`
	Legend        map[string]json.RawMessage `json:"legend,omitempty"`
	Probabilities map[string]float64         `json:"probabilities,omitempty"`
}

var (
	errAnswerCredential    = errors.New("decision answer contains the API key")
	errInvalidDistribution = errors.New("decision response has invalid score probabilities")
)

func validateAnswers(wire map[string]wireAnswer, expected map[string]checkedQuestion, key string) (map[string]Answer, error) {
	out := make(map[string]Answer, len(expected))
	for name, a := range wire {
		spec, ok := expected[name]
		if !ok {
			return nil, errors.New("decision response has an unexpected answer name")
		}
		if strings.Contains(name, key) {
			return nil, errAnswerCredential
		}
		result, err := validateAnswer(a, spec, key)
		if err != nil {
			return nil, err
		}
		out[name] = result
	}
	if len(out) != len(expected) {
		return nil, errors.New("decision response is missing one or more answers")
	}
	return out, nil
}

func validateAnswer(a wireAnswer, spec checkedQuestion, key string) (Answer, error) {
	if a.Type == "refusal" {
		return Answer{}, errors.New("decision model refused a question")
	}
	if a.Type != spec.kind {
		return Answer{}, errors.New("decision response has an unexpected answer type")
	}
	result := Answer{Type: a.Type}
	switch a.Type {
	case choiceType:
		if _, ok := spec.choices[a.Choice]; !ok {
			return Answer{}, errors.New("decision response has an invalid choice")
		}
		if strings.Contains(a.Choice, key) {
			return Answer{}, errAnswerCredential
		}
		if spec.legacy {
			result.Type = ""
		}
		result.Choice = a.Choice
	case noulType:
		if !between(a.Noul, 1) {
			return Answer{}, errors.New("decision response is missing a noul probability between 0 and 1")
		}
		result.Noul = a.Noul
		return result, nil
	case scoreType:
		var err error
		result, err = validateScore(a, len(spec.levels), key)
		if err != nil {
			return Answer{}, err
		}
	}
	if !between(a.Confidence, 1) {
		return Answer{}, errors.New("decision response is missing a confidence between 0 and 1")
	}
	result.Confidence = a.Confidence
	return result, nil
}

func between(n *float64, max float64) bool { return n != nil && 0 <= *n && *n <= max }

func validateScore(a wireAnswer, levels int, key string) (Answer, error) {
	if !between(a.Score, float64(levels-1)) {
		return Answer{}, errors.New("decision response is missing a score within the requested levels")
	}
	var rawProbs map[string]*float64
	if json.Unmarshal(a.Probabilities, &rawProbs) != nil || len(rawProbs) != levels {
		return Answer{}, errInvalidDistribution
	}
	probs := make(map[string]float64, levels)
	legend := make(map[string]json.RawMessage, levels)
	if len(a.Legend) != levels {
		return Answer{}, errors.New("decision response has an invalid score legend")
	}
	for i := range levels {
		index := strconv.Itoa(i)
		if !between(rawProbs[index], 1) {
			return Answer{}, errInvalidDistribution
		}
		probs[index] = *rawProbs[index]
		level := a.Legend[index]
		if !description(level, false) {
			return Answer{}, errors.New("decision response has an invalid score legend")
		}
		var decoded any
		decoder := json.NewDecoder(bytes.NewReader(level))
		decoder.UseNumber()
		if err := decoder.Decode(&decoded); err != nil {
			return Answer{}, errors.New("decision response has an invalid score legend")
		}
		if containsCredential(decoded, key) {
			return Answer{}, errAnswerCredential
		}
		// Emit the checked value, not the original JSON with potentially duplicate keys.
		legend[index], _ = json.Marshal(decoded)
	}
	return Answer{Type: scoreType, Score: a.Score, Legend: legend, Probabilities: probs}, nil
}

func containsCredential(value any, key string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, key)
	case map[string]any:
		for name, child := range value {
			if strings.Contains(name, key) || containsCredential(child, key) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if containsCredential(child, key) {
				return true
			}
		}
	}
	return false
}
