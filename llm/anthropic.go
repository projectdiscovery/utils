package llm

import (
	"context"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/projectdiscovery/utils/errkit"
)

// ProviderAnthropic talks to the Claude Messages API through Anthropic's SDK.
const ProviderAnthropic = "anthropic"

// anthropicMaxTokens keeps a non-streaming request under the SDK's HTTP
// timeout while leaving room for adaptive thinking before the answer.
const anthropicMaxTokens = 16000

// anthropicFallbackModels accept server-side refusal fallbacks. Other models
// reject the parameter, so it is only sent to these.
var anthropicFallbackModels = map[string]struct{}{
	"claude-fable-5-2":  {},
	"claude-fable-5-1":  {},
	"claude-opus-5-5":   {},
	"claude-opus-5":     {},
	"claude-sonnet-5-5": {},
}

type anthropicBackend struct {
	client anthropic.Client
}

func newAnthropicBackend(baseURL, apiKey string, timeout time.Duration) *anthropicBackend {
	opts := []option.RequestOption{option.WithBaseURL(baseURL), option.WithRequestTimeout(timeout)}
	// Without an explicit key the SDK resolves ANTHROPIC_API_KEY and saved profiles itself.
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	return &anthropicBackend{client: anthropic.NewClient(opts...)}
}

func (b *anthropicBackend) complete(ctx context.Context, model string, req Request) (string, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     model,
		MaxTokens: anthropicMaxTokens,
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(req.Prompt))},
	}

	system := req.System
	if req.Format.JSON {
		// The Messages API has no schema-less JSON mode, so ask for it in the system prompt.
		system = strings.TrimSpace(system + "\n\nRespond with a single JSON value and nothing else.")
	}
	if system != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: system}}
	}

	if _, ok := anthropicFallbackModels[model]; ok {
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	message, err := b.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return "", errkit.Wrap(err, "llm provider request failed")
	}

	switch message.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", errkit.Newf("llm provider refused the request (%s): %s", message.StopDetails.Category, message.StopDetails.Explanation)
	case anthropic.BetaStopReasonMaxTokens:
		return "", errkit.Newf("llm response truncated after %d tokens, raise the model output limit", message.Usage.OutputTokens)
	}

	var text strings.Builder
	for _, block := range message.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			text.WriteString(b.Text)
		case anthropic.BetaFallbackBlock:
			// Output before a fallback belongs to the model that declined, keep only the final answer.
			text.Reset()
		}
	}
	return strings.TrimSpace(text.String()), nil
}
