package conformance_test

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/owainlewis/neo/internal/llm"
)

const (
	toolID      = "call_1"
	toolName    = "echo"
	toolOutput  = "echo result"
	imageData   = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO/a2XkAAAAASUVORK5CYII="
	imageMIME   = "image/png"
	imageURL    = "data:" + imageMIME + ";base64," + imageData
	unknownStop = "FUTURE_STOP"
)

type object = map[string]any
type wireCase struct {
	text                                        string
	tool, emptyArgs, emptyToolStop, unknownStop bool
	usage                                       llm.Usage
}
type protocol struct {
	encode                                                             func(wireCase) string
	replayID, replayName, replayArgs, resultID, resultName, resultText string
	image, mime, effort                                                string
	imageValue                                                         string
	budgets                                                            [3]int
	emptyToolStop                                                      bool
}

var anthropicWire = protocol{
	encode: anthropicResponse, emptyToolStop: true,
	replayID: "messages.1.content.0.id", replayName: "messages.1.content.0.name", replayArgs: "messages.1.content.0.input",
	resultID: "messages.2.content.0.tool_use_id", resultText: "messages.2.content.0.content",
	image: "messages.0.content.0.source.data", mime: "messages.0.content.0.source.media_type", imageValue: imageData,
	effort: "thinking.budget_tokens", budgets: [3]int{2048, 8192, 16384},
}
var googleWire = protocol{
	encode:   googleResponse,
	replayID: "contents.1.parts.0.functionCall.id", replayName: "contents.1.parts.0.functionCall.name", replayArgs: "contents.1.parts.0.functionCall.args",
	resultID: "contents.2.parts.0.functionResponse.id", resultName: "contents.2.parts.0.functionResponse.name", resultText: "contents.2.parts.0.functionResponse.response.output",
	image: "contents.0.parts.0.inlineData.data", mime: "contents.0.parts.0.inlineData.mimeType", imageValue: imageData,
	effort: "generationConfig.thinkingConfig.thinkingBudget", budgets: [3]int{1024, 8192, 24576},
}
var responsesWire = protocol{
	encode:   func(c wireCase) string { return jsonText(responsesResponse(c)) },
	replayID: "input.1.call_id", replayName: "input.1.name", replayArgs: "input.1.arguments",
	resultID: "input.2.call_id", resultText: "input.2.output",
	image: "input.0.content.0.image_url", imageValue: imageURL, effort: "reasoning.effort",
}
var chatWire = protocol{
	encode: chatResponse, emptyToolStop: true,
	replayID: "messages.1.tool_calls.0.id", replayName: "messages.1.tool_calls.0.function.name", replayArgs: "messages.1.tool_calls.0.function.arguments",
	resultID: "messages.2.tool_call_id", resultText: "messages.2.content",
	image: "messages.0.content.0.image_url.url", imageValue: imageURL, effort: "reasoning_effort",
}

func jsonText(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func sse(events ...object) string {
	var b strings.Builder
	for _, ev := range events {
		fmt.Fprintf(&b, "data: %s\n\n", jsonText(ev))
	}
	return b.String()
}

func anthropicResponse(c wireCase) string {
	u := c.usage
	events := []object{{"type": "message_start", "message": object{"usage": object{
		"input_tokens": u.InputTokens, "cache_creation_input_tokens": u.CacheCreationTokens,
		"cache_read_input_tokens": u.CacheReadTokens, "output_tokens": 0,
	}}}}
	stop := "end_turn"
	if c.tool || c.emptyToolStop {
		stop = "tool_use"
	} else if c.unknownStop {
		stop = unknownStop
	}
	if c.tool {
		events = append(events, object{"type": "content_block_start", "index": 0, "content_block": object{"type": "tool_use", "id": toolID, "name": toolName, "input": object{}}})
		if !c.emptyArgs {
			events = append(events, object{"type": "content_block_delta", "index": 0, "delta": object{"type": "input_json_delta", "partial_json": "{\"value\":\"sample\"}"}})
		}
	} else {
		events = append(events, object{"type": "content_block_start", "index": 0, "content_block": object{"type": "text", "text": c.text}})
	}
	return sse(append(events, object{"type": "content_block_stop", "index": 0}, object{"type": "message_delta", "delta": object{"stop_reason": stop}, "usage": object{"output_tokens": u.OutputTokens}}, object{"type": "message_stop"})...)
}

func googleResponse(c wireCase) string {
	part := object{"text": c.text}
	if c.tool {
		call := object{"id": toolID, "name": toolName}
		if !c.emptyArgs {
			call["args"] = object{"value": "sample"}
		}
		part = object{"functionCall": call}
	}
	stop := "STOP"
	if c.unknownStop {
		stop = unknownStop
	}
	u := c.usage
	thoughts := min(1, u.OutputTokens)
	return jsonText(object{"candidates": []object{{"finishReason": stop, "content": object{"role": "model", "parts": []object{part}}}},
		"usageMetadata": object{"promptTokenCount": u.InputTokens + u.CacheReadTokens, "cachedContentTokenCount": u.CacheReadTokens, "candidatesTokenCount": u.OutputTokens - thoughts, "thoughtsTokenCount": thoughts}})
}

func responsesResponse(c wireCase) object {
	item := object{"type": "message", "role": "assistant", "content": []object{{"type": "output_text", "text": c.text}}}
	if c.tool {
		args := "{\"value\":\"sample\"}"
		if c.emptyArgs {
			args = ""
		}
		item = object{"type": "function_call", "call_id": toolID, "name": toolName, "arguments": args}
	}
	status := "completed"
	if c.unknownStop {
		status = unknownStop
	}
	u := c.usage
	return object{"status": status, "output": []object{item}, "usage": object{"input_tokens": u.InputTokens + u.CacheReadTokens, "output_tokens": u.OutputTokens, "input_tokens_details": object{"cached_tokens": u.CacheReadTokens}}}
}

func codexResponse(c wireCase) string {
	out := responsesResponse(c)
	item := out["output"].([]object)[0]
	delete(out, "output")
	return sse(object{"type": "response.output_item.done", "item": item}, object{"type": "response.completed", "response": out})
}

func chatResponse(c wireCase) string {
	msg := object{"role": "assistant", "content": c.text}
	stop := "stop"
	if c.tool {
		fn := object{"name": toolName}
		if !c.emptyArgs {
			fn["arguments"] = "{\"value\":\"sample\"}"
		}
		msg["tool_calls"] = []object{{"id": toolID, "type": "function", "function": fn}}
	}
	if c.tool || c.emptyToolStop {
		stop = "tool_calls"
	} else if c.unknownStop {
		stop = unknownStop
	}
	u := c.usage
	return jsonText(object{"choices": []object{{"finish_reason": stop, "message": msg}}, "usage": object{
		"prompt_tokens": u.PromptTokens(), "completion_tokens": u.OutputTokens,
		"prompt_tokens_details": object{"cached_tokens": u.CacheReadTokens, "cache_write_tokens": u.CacheCreationTokens},
	}})
}
