// Package questions defines the bounded decision protocol independently of
// model runtimes and generates typed answers from option probabilities.
package questions

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Request bounds of the decision protocol.
const (
	MaxQuestions         = 16
	MaxOptions           = 16
	MaxStateBytes        = 16 * 1024
	MaxInstructionsBytes = 1024
	MaxOptionBytes       = 256
)

func bounded(value string, limit int) bool {
	return len(value) <= limit && !strings.ContainsRune(value, 0)
}

// content reads a question decoded as a pointer or built as a value.
func content(question protocol.DecisionQuestion) (instructions string, binary map[string]string, choices map[string]*string, levels []string, known bool) {
	switch data := question.Data.(type) {
	case *protocol.DecisionQuestionNoulPayload:
		if data == nil {
			return "", nil, nil, nil, false
		}
		return content(protocol.DecisionQuestion{Kind: question.Kind, Data: *data})
	case *protocol.DecisionQuestionChoicePayload:
		if data == nil {
			return "", nil, nil, nil, false
		}
		return content(protocol.DecisionQuestion{Kind: question.Kind, Data: *data})
	case *protocol.DecisionQuestionScorePayload:
		if data == nil {
			return "", nil, nil, nil, false
		}
		return content(protocol.DecisionQuestion{Kind: question.Kind, Data: *data})
	case protocol.DecisionQuestionNoulPayload:
		return data.Instructions, data.Criteria, nil, nil, question.Kind == "noul"
	case protocol.DecisionQuestionChoicePayload:
		return data.Instructions, nil, data.Criteria, nil, question.Kind == "choice"
	case protocol.DecisionQuestionScorePayload:
		return data.Instructions, nil, nil, data.Criteria, question.Kind == "score"
	}
	return "", nil, nil, nil, false
}

// ValidateRequest checks the protocol bounds of a request. The model
// identity belongs to the registry and is not checked here.
func ValidateRequest(request *protocol.DecisionRequest) error {
	fault := func(message string) error {
		return &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: message}
	}
	if request == nil || !bounded(request.State, MaxStateBytes) || len(request.Questions) == 0 || len(request.Questions) > MaxQuestions {
		return fault("invalid decision request")
	}
	for id, question := range request.Questions {
		if id == "" || !bounded(id, 128) {
			return fault("invalid decision question identity")
		}
		instructions, binary, choices, levels, known := content(question)
		switch {
		case !known:
			return fault("invalid decision request")
		case question.Kind == "noul":
			for key, value := range binary {
				if key != "false" && key != "true" || !bounded(value, MaxOptionBytes) {
					return fault("invalid binary decision criteria")
				}
			}
		case question.Kind == "choice":
			if len(choices) == 0 || len(choices) > MaxOptions {
				return fault("invalid decision choices")
			}
			for key, value := range choices {
				if key == "" || !bounded(key, MaxOptionBytes) || value != nil && !bounded(*value, MaxOptionBytes) {
					return fault("invalid decision choices")
				}
			}
		default:
			if len(levels) < 2 || len(levels) > 10 {
				return fault("invalid decision score criteria")
			}
			for _, value := range levels {
				if !bounded(value, MaxOptionBytes) {
					return fault("invalid decision score criteria")
				}
			}
		}
		if strings.TrimSpace(instructions) == "" || !bounded(instructions, MaxInstructionsBytes) {
			return fault("invalid decision instructions")
		}
	}
	return nil
}

// Option is one legal outcome in a question's scoring order.
type Option struct {
	Key         string
	Description *string
}

// Question has kind "noul" (false, true), "choice" (sorted keys)
// or "score" (zero-based levels in the original order).
type Question struct {
	ID, Kind, Instructions string
	Options                []Option
}

// Describe converts a validated question into independent, ordered options.
func Describe(name string, question protocol.DecisionQuestion) Question {
	instructions, binary, choices, levels, _ := content(question)
	result := Question{ID: name, Kind: question.Kind, Instructions: instructions}
	switch question.Kind {
	case "noul":
		for _, key := range []string{"false", "true"} {
			item := Option{Key: key}
			if description, present := binary[key]; present {
				item.Description = &description
			}
			result.Options = append(result.Options, item)
		}
	case "choice":
		keys := make([]string, 0, len(choices))
		for key := range choices {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			item := Option{Key: key}
			if value := choices[key]; value != nil {
				description := *value
				item.Description = &description
			}
			result.Options = append(result.Options, item)
		}
	case "score":
		for index, description := range levels {
			result.Options = append(result.Options, Option{Key: strconv.Itoa(index), Description: &description})
		}
	}
	return result
}

// Answer validates and formats probabilities for a previously validated question.
func Answer(q Question, probabilities []float64) (protocol.DecisionAnswer, error) {
	count := len(q.Options)
	if count == 0 || len(probabilities) != count {
		return protocol.DecisionAnswer{}, errors.New("invalid decision probability count")
	}
	sum := 0.0
	for _, p := range probabilities {
		if !(p >= 0 && p <= 1) {
			return protocol.DecisionAnswer{}, errors.New("invalid decision probability")
		}
		sum += p
	}
	if math.Abs(sum-1) > 1e-6 {
		return protocol.DecisionAnswer{}, errors.New("invalid decision probability sum")
	}
	best := 0
	for index := range probabilities {
		if probabilities[index] > probabilities[best] {
			best = index
		}
	}
	switch q.Kind {
	case "noul":
		for index, item := range q.Options {
			if item.Key == "true" {
				return protocol.DecisionAnswer{Kind: "noul", Data: protocol.DecisionAnswerNoulPayload{
					Noul: float32(probabilities[index]),
				}}, nil
			}
		}
		return protocol.DecisionAnswer{}, errors.New("binary option is missing")
	case "choice":
		confidence := 1.0
		if count >= 2 {
			uniform := 1 / float64(count)
			confidence = max((probabilities[best]-uniform)/(1-uniform), 0)
		}
		mapped := make(map[string]float32, count)
		for index, item := range q.Options {
			mapped[item.Key] = float32(probabilities[index])
		}
		return protocol.DecisionAnswer{Kind: "choice", Data: protocol.DecisionAnswerChoicePayload{
			Choice: q.Options[best].Key, Probabilities: mapped, Confidence: float32(confidence),
		}}, nil
	}
	score, distance, uniform := 0.0, 0.0, 0.0
	levels := make([]float32, count)
	legend := make([]string, count)
	for index, probability := range probabilities {
		score += float64(index) * probability
		distance += probability * math.Abs(float64(index-best))
		uniform += math.Abs(float64(index)-float64(count-1)/2) / float64(count)
		levels[index] = float32(probability)
		legend[index] = *q.Options[index].Description
	}
	return protocol.DecisionAnswer{Kind: "score", Data: protocol.DecisionAnswerScorePayload{
		Score: float32(score), Legend: legend, Probabilities: levels, Confidence: float32(max(1-distance/uniform, 0)),
	}}, nil
}
