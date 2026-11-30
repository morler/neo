package decision

import (
	"bytes"
	"encoding/json"
	"errors"
)

type systemOneRequest struct {
	Model     string                       `json:"model"`
	State     json.RawMessage              `json:"state"`
	Questions map[string]systemOneQuestion `json:"questions"`
}

type systemOneQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

type openAIRequest struct {
	Model     string           `json:"model"`
	Input     string           `json:"input"`
	Questions []openAIQuestion `json:"questions"`
}

type openAIQuestion struct {
	Type string `json:"type"`
	Question
}

const choiceType = "choice"

func (c *Client) encode(input Input) ([]byte, error) {
	if c.provider == "openai" {
		state := bytes.TrimSpace(input.State)
		text := string(state)
		if state[0] == '"' {
			if err := json.Unmarshal(state, &text); err != nil {
				return nil, errors.New("invalid decision state text")
			}
		}
		questions := make([]openAIQuestion, 0, len(input.Questions))
		for _, q := range input.Questions {
			questions = append(questions, openAIQuestion{Type: choiceType, Question: q})
		}
		return json.Marshal(openAIRequest{Model: c.model, Input: text, Questions: questions})
	}
	questions := make(map[string]systemOneQuestion, len(input.Questions))
	for _, q := range input.Questions {
		criteria := make(map[string]string, len(q.Choices))
		for _, choice := range q.Choices {
			criteria[choice.Value] = choice.Description
		}
		questions[q.Name] = systemOneQuestion{Type: choiceType, Instructions: q.Instructions, Criteria: criteria}
	}
	return json.Marshal(systemOneRequest{Model: c.model, State: input.State, Questions: questions})
}

type wireAnswer struct {
	Type       string   `json:"type"`
	Name       string   `json:"name"`
	Choice     string   `json:"choice"`
	Confidence *float64 `json:"confidence"`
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
			answers[a.Name] = a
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
