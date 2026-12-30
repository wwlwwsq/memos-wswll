package ai

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v3"
	"github.com/pkg/errors"
	"google.golang.org/genai"
)

// streamTextTimeout bounds a streaming text generation call. A streamed answer
// may run longer than a short JSON reply; a local service often has to load
// the model into memory before its first token arrives.
func streamTextTimeout(spec ProviderSpec) time.Duration {
	if spec.Local {
		return 10 * time.Minute
	}
	return 2 * time.Minute
}

// StreamText asks the configured text model to answer and hands each piece of
// the reply to onDelta as it arrives. A non-nil error from onDelta stops the
// call and is returned as is. A reply that produces no text is an unusable
// response.
func StreamText(ctx context.Context, cfg ProviderConfig, model, instruction, input string, onDelta func(string) error) error {
	// An unknown type has no protocol and ends in the default case.
	spec, _ := LookupSpec(cfg.Type)
	client := NewHTTPClient(streamTextTimeout(spec))
	switch spec.Protocol {
	case ProtocolOpenAI:
		return streamOpenAIText(ctx, cfg, client, model, instruction, input, onDelta)
	case ProtocolGemini:
		return streamGeminiText(ctx, cfg, client, model, instruction, input, onDelta)
	case ProtocolAnthropic:
		return streamAnthropicText(ctx, cfg, client, model, instruction, input, onDelta)
	default:
		return errors.Wrap(ErrCapabilityUnsupported, "text generation")
	}
}

func streamOpenAIText(ctx context.Context, cfg ProviderConfig, client *http.Client, model, instruction, input string, onDelta func(string) error) error {
	sdk, err := NewOpenAIClient(cfg, client)
	if err != nil {
		return err
	}
	stream := sdk.Chat.Completions.NewStreaming(ctx, openai.ChatCompletionNewParams{
		Model:    model,
		Messages: []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(instruction), openai.UserMessage(input)},
	}, RequestOptions(ctx)...)
	defer stream.Close()
	emitted := false
	for stream.Next() {
		chunk := stream.Current()
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		emitted = true
		if err := onDelta(delta); err != nil {
			return err
		}
	}
	if err := stream.Err(); err != nil {
		return err
	}
	if !emitted {
		return errors.Wrap(ErrUnusableResponse, "empty text generation")
	}
	return nil
}

func streamAnthropicText(ctx context.Context, cfg ProviderConfig, client *http.Client, model, instruction, input string, onDelta func(string) error) error {
	sdk, err := NewAnthropicClient(cfg, client)
	if err != nil {
		return err
	}
	stream := sdk.Messages.NewStreaming(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: anthropicMaxTokens,
		System:    []anthropic.TextBlockParam{{Text: instruction}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(input))},
	}, anthropicRequestOptions(ctx)...)
	defer stream.Close()
	emitted := false
	for stream.Next() {
		event := stream.Current()
		delta, ok := event.AsAny().(anthropic.ContentBlockDeltaEvent)
		if !ok || delta.Delta.Type != "text_delta" || delta.Delta.Text == "" {
			continue
		}
		emitted = true
		if err := onDelta(delta.Delta.Text); err != nil {
			return err
		}
	}
	if err := stream.Err(); err != nil {
		return err
	}
	if !emitted {
		return errors.Wrap(ErrUnusableResponse, "empty text generation")
	}
	return nil
}

func streamGeminiText(ctx context.Context, cfg ProviderConfig, client *http.Client, model, instruction, input string, onDelta func(string) error) error {
	sdk, err := NewGeminiClient(ctx, cfg, client)
	if err != nil {
		return err
	}
	emitted := false
	for response, err := range sdk.Models.GenerateContentStream(ctx, strings.TrimPrefix(model, "models/"), genai.Text(input), &genai.GenerateContentConfig{
		SystemInstruction: genai.NewContentFromText(instruction, genai.RoleUser),
	}) {
		if err != nil {
			return err
		}
		if response == nil {
			continue
		}
		text := response.Text()
		if text == "" {
			continue
		}
		emitted = true
		if err := onDelta(text); err != nil {
			return err
		}
	}
	if !emitted {
		return errors.Wrap(ErrUnusableResponse, "empty text generation")
	}
	return nil
}
