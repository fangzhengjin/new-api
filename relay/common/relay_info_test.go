package common

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/convmeta"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayInfoGetFinalRequestRelayFormatPrefersExplicitFinal(t *testing.T) {
	info := &RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		RequestConversionChain:  []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude},
		FinalRequestRelayFormat: types.RelayFormatOpenAIResponses,
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatOpenAIResponses), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatFallsBackToConversionChain(t *testing.T) {
	info := &RelayInfo{
		RelayFormat:            types.RelayFormatOpenAI,
		RequestConversionChain: []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude},
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatClaude), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatFallsBackToRelayFormat(t *testing.T) {
	info := &RelayInfo{
		RelayFormat: types.RelayFormatGemini,
	}

	require.Equal(t, types.RelayFormat(types.RelayFormatGemini), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoGetFinalRequestRelayFormatNilReceiver(t *testing.T) {
	var info *RelayInfo
	require.Equal(t, types.RelayFormat(""), info.GetFinalRequestRelayFormat())
}

func TestRelayInfoUserResponseModelVisibility(t *testing.T) {
	newInfo := func(format types.RelayFormat, hidden bool) *RelayInfo {
		settings := dto.ChannelSettings{}
		if hidden {
			settings.UserHiddenModelMappings = []string{"requested"}
		}
		return &RelayInfo{
			OriginModelName: "requested",
			RelayFormat:     format,
			ChannelMeta: &ChannelMeta{
				IsModelMapped:     true,
				UpstreamModelName: "upstream",
				ChannelSetting:    settings,
			},
		}
	}

	for _, format := range []types.RelayFormat{
		types.RelayFormatOpenAI,
		types.RelayFormatClaude,
		types.RelayFormatGemini,
		types.RelayFormatOpenAIResponses,
		types.RelayFormatOpenAIResponsesCompaction,
	} {
		t.Run(string(format), func(t *testing.T) {
			info := newInfo(format, true)
			assert.True(t, info.ShouldHideModelMappingFromUsers())
			assert.Equal(t, "requested", info.GetUserResponseModelOverride())
			assert.Equal(t, "requested", info.GetUserResponseModelName())
		})
	}

	for _, format := range []types.RelayFormat{
		types.RelayFormatOpenAIAlphaSearch,
		types.RelayFormatOpenAIRealtime,
		types.RelayFormatOpenAIAudio,
		types.RelayFormatOpenAIImage,
		types.RelayFormatEmbedding,
		types.RelayFormatRerank,
		types.RelayFormatTask,
	} {
		t.Run(string(format), func(t *testing.T) {
			info := newInfo(format, true)
			assert.False(t, info.ShouldHideModelMappingFromUsers())
			assert.Empty(t, info.GetUserResponseModelOverride())
			assert.Equal(t, "upstream", info.GetUserResponseModelName())
		})
	}

	for _, test := range []struct {
		name      string
		relayMode int
		request   dto.Request
	}{
		{name: "legacy embedding mode", relayMode: relayconstant.RelayModeEmbeddings},
		{name: "native embedding request", request: &dto.GeminiEmbeddingRequest{}},
		{name: "native batch embedding request", request: &dto.GeminiBatchEmbeddingRequest{}},
	} {
		t.Run("gemini "+test.name, func(t *testing.T) {
			info := newInfo(types.RelayFormatGemini, true)
			info.RelayMode = test.relayMode
			info.Request = test.request

			assert.False(t, info.ShouldHideModelMappingFromUsers())
			assert.Empty(t, info.GetUserResponseModelOverride())
			assert.Equal(t, "upstream", info.GetUserResponseModelName())
		})
	}

	visible := newInfo(types.RelayFormatOpenAI, false)
	assert.False(t, visible.ShouldHideModelMappingFromUsers())
	assert.Empty(t, visible.GetUserResponseModelOverride())
	assert.Equal(t, "upstream", visible.GetUserResponseModelName())

	notMapped := newInfo(types.RelayFormatOpenAI, true)
	notMapped.IsModelMapped = false
	assert.False(t, notMapped.ShouldHideModelMappingFromUsers())
	assert.Empty(t, notMapped.GetUserResponseModelOverride())
	assert.Equal(t, "upstream", notMapped.GetUserResponseModelName())
}

func TestRelayInfoMetaTypedNilReceiver(t *testing.T) {
	var info *RelayInfo
	var meta convmeta.Meta = info

	assert.Empty(t, meta.GetOriginModelName())
	assert.Empty(t, meta.GetUpstreamModelName())
	assert.False(t, meta.HasChannelMeta())
	assert.Zero(t, meta.GetChannelID())
	assert.Zero(t, meta.GetChannelType())
	assert.False(t, meta.GetIsStream())
	assert.Empty(t, meta.GetReasoningEffort())
	assert.Nil(t, meta.ReasoningState())
	assert.Zero(t, meta.GetEstimatePromptTokens())
	assert.Zero(t, meta.GetSendResponseCount())

	assert.NotPanics(t, func() {
		meta.SetReasoningEffort("high")
		meta.IncrSendResponseCount()
		meta.AppendRequestConversion(types.RelayFormatClaude)
		meta.SetResponsesToolState(&convmeta.ResponsesToolState{})
	})
	assert.Nil(t, meta.ResponsesToolState())

	firstState := meta.EnsureClaudeConvertInfo()
	secondState := meta.EnsureClaudeConvertInfo()
	require.NotNil(t, firstState)
	require.NotNil(t, secondState)
	assert.Equal(t, convmeta.LastMessageTypeNone, firstState.LastMessagesType)
	assert.NotSame(t, firstState, secondState)

	firstOptions := meta.ConvOptions()
	secondOptions := meta.ConvOptions()
	require.NotNil(t, firstOptions)
	require.NotNil(t, secondOptions)
	assert.NotSame(t, firstOptions, secondOptions)
	assert.NotNil(t, firstOptions.Claude.DefaultMaxTokens)
	assert.NotNil(t, firstOptions.Gemini.SupportsImagine)
	assert.NotNil(t, firstOptions.Gemini.SafetySetting)
	assert.NotNil(t, firstOptions.PreserveThinkingSuffix)
	assert.NotNil(t, firstOptions.PreserveEffortTail)
}

func TestRelayInfoResponsesToolStateRoundTrip(t *testing.T) {
	info := &RelayInfo{}
	state := &convmeta.ResponsesToolState{CustomToolNames: map[string]struct{}{"exec": {}}}

	info.SetResponsesToolState(state)
	assert.Same(t, state, info.ResponsesToolState())
	assert.True(t, convmeta.ResponsesToolStateOf(info).IsCustomTool("exec"))

	info.SetResponsesToolState(nil)
	assert.Nil(t, info.ResponsesToolState())
	assert.False(t, convmeta.ResponsesToolStateOf(info).IsCustomTool("exec"))
}

func TestGenRelayInfoCapturesRequestReasoningEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name        string
		path        string
		relayFormat types.RelayFormat
		request     dto.Request
		expected    string
	}{
		{
			name:        "OpenAI chat top-level effort",
			path:        "/v1/chat/completions",
			relayFormat: types.RelayFormatOpenAI,
			request:     &dto.GeneralOpenAIRequest{Model: "gpt-5.6-sol", ReasoningEffort: " high "},
			expected:    "high",
		},
		{
			name:        "OpenRouter nested chat effort",
			path:        "/v1/chat/completions",
			relayFormat: types.RelayFormatOpenAI,
			request:     &dto.GeneralOpenAIRequest{Model: "anthropic/claude", Reasoning: json.RawMessage(`{"effort":"xhigh"}`)},
			expected:    "xhigh",
		},
		{
			name:        "OpenAI Responses effort",
			path:        "/v1/responses",
			relayFormat: types.RelayFormatOpenAIResponses,
			request:     &dto.OpenAIResponsesRequest{Model: "gpt-5.6-sol", Reasoning: &dto.Reasoning{Effort: "max"}},
			expected:    "max",
		},
		{
			name:        "explicit none is preserved",
			path:        "/v1/responses",
			relayFormat: types.RelayFormatOpenAIResponses,
			request:     &dto.OpenAIResponsesRequest{Model: "gpt-5.6-sol", Reasoning: &dto.Reasoning{Effort: "none"}},
			expected:    "none",
		},
		{
			name:        "non-string nested effort is ignored",
			path:        "/v1/chat/completions",
			relayFormat: types.RelayFormatOpenAI,
			request:     &dto.GeneralOpenAIRequest{Model: "anthropic/claude", Reasoning: json.RawMessage(`{"effort":42}`)},
			expected:    "",
		},
		{
			name:        "Claude output config effort",
			path:        "/v1/messages",
			relayFormat: types.RelayFormatClaude,
			request:     &dto.ClaudeRequest{Model: "claude-opus-4-7", OutputConfig: json.RawMessage(`{"effort":"medium"}`)},
			expected:    "medium",
		},
		{
			name:        "Gemini thinking level",
			path:        "/v1beta/models/gemini-3-pro:generateContent",
			relayFormat: types.RelayFormatGemini,
			request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{
				ThinkingConfig: &dto.GeminiThinkingConfig{ThinkingLevel: "low"},
			}},
			expected: "low",
		},
		{
			name:        "Gemini uppercase enum thinking level is canonicalized",
			path:        "/v1beta/models/gemini-3.7-flash:generateContent",
			relayFormat: types.RelayFormatGemini,
			request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{
				ThinkingConfig: &dto.GeminiThinkingConfig{ThinkingLevel: " MEDIUM "},
			}},
			expected: "medium",
		},
		{
			name:        "Gemini unknown thinking level is recorded in normalized form",
			path:        "/v1beta/models/gemini-3.7-flash:generateContent",
			relayFormat: types.RelayFormatGemini,
			request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{
				ThinkingConfig: &dto.GeminiThinkingConfig{ThinkingLevel: "ULTRA"},
			}},
			// 上游无法识别的强度按小写规范化记录，既不与标准枚举混淆，也保留“调用方确实设过值”。
			expected: "ultra",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("POST", tt.path, nil)

			info, err := GenRelayInfo(ctx, tt.relayFormat, tt.request, nil)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, info.ReasoningEffort)
			assert.Equal(t, tt.expected, info.ReasoningEffortRequest)
		})
	}
}

func TestUpdateReasoningEffortForUpstreamJSON(t *testing.T) {
	tests := []struct {
		name        string
		info        *RelayInfo
		body        string
		wantRequest string
		wantFinal   string
	}{
		{
			name:        "preserves requested and final values",
			info:        &RelayInfo{ReasoningEffortRequest: "xhigh"},
			body:        `{"model":"gpt-5.6-sol","reasoning_effort":"high"}`,
			wantRequest: "xhigh",
			wantFinal:   "high",
		},
		{name: "reads Claude effort", info: &RelayInfo{}, body: `{"model":"claude-opus-4-8","output_config":{"effort":"high"}}`, wantFinal: "high"},
		{name: "reads Gemini effort", info: &RelayInfo{}, body: `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"low"}}}`, wantFinal: "low"},
		{name: "does not infer GPT default", info: &RelayInfo{}, body: `{"model":"gpt-5.6-sol"}`},
		{name: "does not infer Claude default", info: &RelayInfo{}, body: `{"model":"claude-opus-4-8"}`},
		{name: "does not infer effort from model suffix", info: &RelayInfo{}, body: `{"model":"gpt-5.6-sol-xhigh"}`},
		{name: "recognizes disabled DeepSeek thinking", info: &RelayInfo{}, body: `{"model":"deepseek-v4-chat","thinking":{"type":"disabled"}}`, wantFinal: "none"},
		{name: "does not treat disabled Claude thinking as effort", info: &RelayInfo{}, body: `{"model":"claude-opus-4-8","thinking":{"type":"disabled"}}`},
		{name: "recognizes disabled reasoning", info: &RelayInfo{}, body: `{"model":"gpt-5.6-sol","reasoning":{"enabled":false}}`, wantFinal: "none"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			UpdateReasoningEffortForUpstreamJSON(test.info, []byte(test.body))

			assert.Equal(t, test.wantRequest, test.info.ReasoningEffortRequest)
			assert.Equal(t, test.wantFinal, test.info.ReasoningEffort)
		})
	}
}

func TestGenRelayInfoKeepsOriginAndLeavesBillingUnset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	const model = "qwen3.8-max@thinking:on@temperature:0.2"
	ctx.Set("original_model", model)

	info, err := GenRelayInfo(ctx, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: model}, nil)
	require.NoError(t, err)
	assert.Equal(t, model, info.OriginModelName)
	assert.Empty(t, info.BillingModelName)
	assert.Equal(t, model, info.GetBillingModelName())
}

func TestInitChannelMetaRestoresRequestReasoningEffortForRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	request := &dto.OpenAIResponsesRequest{
		Model:     "gpt-5.6-sol",
		Reasoning: &dto.Reasoning{Effort: "max"},
	}
	info, err := GenRelayInfo(ctx, types.RelayFormatOpenAIResponses, request, nil)
	require.NoError(t, err)

	info.SetReasoningEffort("high")
	info.ReasoningEffortChecked = true
	info.InitChannelMeta(ctx)
	assert.Equal(t, "max", info.ReasoningEffort)
	assert.False(t, info.ReasoningEffortChecked)

	info.SetReasoningEffort("low")
	info.ReasoningEffortChecked = true
	info.InitChannelMeta(ctx)
	assert.Equal(t, "max", info.ReasoningEffort)
	assert.False(t, info.ReasoningEffortChecked)
}

func TestInitChannelMetaResetsFinalRequestFormatForRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	info := &RelayInfo{
		RelayFormat:             types.RelayFormatOpenAIResponses,
		RequestConversionChain:  []types.RelayFormat{types.RelayFormatOpenAIResponses, types.RelayFormatGemini},
		FinalRequestRelayFormat: types.RelayFormatClaude,
	}

	info.InitChannelMeta(ctx)

	assert.Equal(t, []types.RelayFormat{types.RelayFormatOpenAIResponses}, info.RequestConversionChain)
	assert.Empty(t, info.FinalRequestRelayFormat)
	assert.Equal(t, types.RelayFormat(types.RelayFormatOpenAIResponses), info.GetFinalRequestRelayFormat())
}

func TestReasoningEffortFromRequestAdditionalCases(t *testing.T) {
	tests := []struct {
		name    string
		request dto.Request
		want    string
	}{
		{
			name: "responses compaction effort",
			request: &dto.OpenAIResponsesCompactionRequest{
				Model:     "gpt-5.6-sol",
				Reasoning: &dto.Reasoning{Effort: "xhigh"},
			},
			want: "xhigh",
		},
		{
			name: "disabled OpenRouter reasoning",
			request: &dto.GeneralOpenAIRequest{
				Model:     "gpt-5.6-sol",
				Reasoning: json.RawMessage(`{"enabled":false}`),
			},
			want: "none",
		},
		{
			name: "thinking raw json effort",
			request: &dto.GeneralOpenAIRequest{
				Model:    "gpt-5.6-sol",
				THINKING: json.RawMessage(`{"effort":"medium"}`),
			},
			want: "medium",
		},
		{
			name: "disabled enable_thinking",
			request: &dto.GeneralOpenAIRequest{
				Model:          "gpt-5.6-sol",
				EnableThinking: json.RawMessage(`false`),
			},
			want: "none",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, reasoningEffortFromRequest(test.request))
		})
	}
}

func TestFinalizeReasoningEffortForPassthroughUsesExplicitRequestValue(t *testing.T) {
	tests := []struct {
		name string
		info *RelayInfo
		want string
	}{
		{
			name: "uses explicit request value",
			info: &RelayInfo{Request: &dto.GeneralOpenAIRequest{ReasoningEffort: "HIGH"}},
			want: "high",
		},
		{
			name: "does not infer model default",
			info: &RelayInfo{Request: &dto.GeneralOpenAIRequest{Model: "gpt-5.6-sol"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			FinalizeReasoningEffortForPassthrough(test.info)

			assert.True(t, test.info.ReasoningEffortChecked)
			assert.Equal(t, test.want, test.info.ReasoningEffort)
		})
	}
}

func TestInitChannelMetaAppliesAdvancedCustomRoutePassThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	advancedCustom := &dto.AdvancedCustomConfig{
		Routes: []dto.AdvancedCustomRoute{
			{
				IncomingPath:           "/v1/chat/completions",
				UpstreamPath:           "/v1/chat/completions",
				Models:                 []string{"native-model"},
				PassThroughBodyEnabled: true,
			},
			{
				IncomingPath: "/v1/chat/completions",
				UpstreamPath: "/v1/messages",
				Converter:    relayconvert.ConverterOpenAIChatToClaudeMessages,
			},
		},
	}
	require.NoError(t, advancedCustom.Validate())

	tests := []struct {
		name            string
		channelType     int
		channelSetting  dto.ChannelSettings
		model           string
		wantPassThrough bool
		wantEffort      string
	}{
		{
			name:            "matched route enables pass-through and drops reasoning effort",
			channelType:     constant.ChannelTypeAdvancedCustom,
			model:           "native-model",
			wantPassThrough: true,
			wantEffort:      "",
		},
		{
			name:            "fallback converter route keeps conversion",
			channelType:     constant.ChannelTypeAdvancedCustom,
			model:           "other-model",
			wantPassThrough: false,
			wantEffort:      "high",
		},
		{
			name:            "channel-level pass-through still applies to converter route",
			channelType:     constant.ChannelTypeAdvancedCustom,
			channelSetting:  dto.ChannelSettings{PassThroughBodyEnabled: true},
			model:           "other-model",
			wantPassThrough: true,
			wantEffort:      "",
		},
		{
			name:            "route flag is ignored for other channel types",
			channelType:     constant.ChannelTypeOpenAI,
			model:           "native-model",
			wantPassThrough: false,
			wantEffort:      "high",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			ctx.Set("original_model", tt.model)
			common.SetContextKey(ctx, constant.ContextKeyChannelType, tt.channelType)
			common.SetContextKey(ctx, constant.ContextKeyChannelSetting, tt.channelSetting)
			common.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{AdvancedCustom: advancedCustom})

			info, err := GenRelayInfo(ctx, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: tt.model, ReasoningEffort: "high"}, nil)
			require.NoError(t, err)

			info.InitChannelMeta(ctx)

			assert.Equal(t, tt.wantPassThrough, info.ChannelSetting.PassThroughBodyEnabled)
			assert.Equal(t, tt.wantEffort, info.ReasoningEffort)
		})
	}
}

func TestInitChannelMetaResetsPerAttemptStreamStateAndPreservesRequestState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)

	info, err := GenRelayInfo(ctx, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: "gpt-test"}, nil)
	require.NoError(t, err)

	claudeState := relayconvert.NewClaudeToChatStreamState()
	_, err = claudeState.ConvertChunk(&dto.ClaudeResponse{
		Type:  "content_block_start",
		Index: ptr(7),
		ContentBlock: &dto.ClaudeMediaMessage{
			Type: "tool_use",
			Id:   "toolu_1",
			Name: "lookup",
		},
	})
	require.NoError(t, err)
	_, err = claudeState.ConvertChunk(&dto.ClaudeResponse{
		Type:  "content_block_delta",
		Index: ptr(7),
		Delta: &dto.ClaudeMediaMessage{
			Type:        "input_json_delta",
			PartialJson: ptr(`{"q":"x"}`),
		},
	})
	require.NoError(t, err)

	geminiState, err := relayconvert.NewResponseStreamState(types.RelayFormatOpenAI, types.RelayFormatGemini, relayconvert.ResponseStreamOptions{
		ID:    "chatcmpl_1",
		Model: "gpt-test",
	})
	require.NoError(t, err)

	info.SendResponseCount = 3
	info.EnsureClaudeConvertInfo().Done = true
	info.ClaudeToChatStreamState = claudeState
	info.ChatToGeminiStreamState = geminiState
	info.LastError = types.NewError(assert.AnError, types.ErrorCodeBadResponseBody)
	info.StreamStatus = NewStreamStatus()
	info.StreamStatus.RecordError("attempt 1 soft error")
	info.RecordConversionDiagnostics(context.Background(), []types.ConversionDiagnostic{{
		Code:     "test.loss",
		Message:  "attempt 1 conversion loss",
		Severity: types.ConversionDiagnosticWarning,
		From:     types.RelayFormatClaude,
		To:       types.RelayFormatOpenAI,
	}})

	info.InitChannelMeta(ctx)

	assert.Zero(t, info.SendResponseCount)
	assert.Nil(t, info.ClaudeToChatStreamState)
	assert.Nil(t, info.ChatToGeminiStreamState)

	require.NotNil(t, info.StreamStatus)
	assert.True(t, info.StreamStatus.HasErrors())
	assert.Equal(t, 1, info.StreamStatus.TotalErrorCount())
	diagnostics := info.ConversionDiagnostics()
	require.Len(t, diagnostics, 1)
	assert.Equal(t, "test.loss", diagnostics[0].Code)
	require.NotNil(t, info.LastError)

	freshClaude := relayconvert.NewClaudeToChatStreamState()
	_, err = freshClaude.ConvertChunk(&dto.ClaudeResponse{
		Type:  "content_block_delta",
		Index: ptr(7),
		Delta: &dto.ClaudeMediaMessage{
			Type:        "input_json_delta",
			PartialJson: ptr(`{"q":"x"}`),
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown content block index")

	info.IncrSendResponseCount()
	responses := relayconvert.StreamResponseOpenAI2Claude(&dto.ChatCompletionsStreamResponse{
		Id:    "chatcmpl_retry",
		Model: "gpt-test",
		Choices: []dto.ChatCompletionsStreamResponseChoice{{
			Delta: dto.ChatCompletionsStreamResponseChoiceDelta{Content: ptr("hello")},
		}},
	}, info)
	require.NotEmpty(t, responses)
	assert.Equal(t, "message_start", responses[0].Type)
}

// The playground entry reaches the relay with a raw /pg path; adaptor upstream
// URLs are built from RequestURLPath, so the stored identity must be the /v1
// endpoint and the billing-exempt playground marker must be derived here.
func TestGenRelayInfoNormalizesPlaygroundPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/pg/chat/completions", nil)

	info, err := GenRelayInfo(ctx, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: "gpt-test"}, nil)
	require.NoError(t, err)
	assert.True(t, info.IsPlayground)
	assert.Equal(t, "/v1/chat/completions", info.RequestURLPath)
}

func ptr[T any](value T) *T {
	return &value
}

func TestClaudePromptCacheKeyOverride(t *testing.T) {
	const rule = "context:claude_prompt_cache_key"
	run := func(user int, header, metadata, key string, target types.RelayFormat, enabled bool, existing string) string {
		t.Helper()
		raw, err := common.Marshal(map[string]any{
			"model": "gpt-5.4", "messages": []any{map[string]any{"role": "user", "content": "hello"}},
			"metadata": map[string]any{"user_id": metadata}, "prompt_cache_key": key,
		})
		require.NoError(t, err)
		var req dto.ClaudeRequest
		require.NoError(t, common.Unmarshal(raw, &req))
		info := &RelayInfo{
			ChannelMeta: &ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: req.Model},
			RelayFormat: types.RelayFormatClaude, Request: &req, UserId: user,
			RequestHeaders: map[string]string{"X-Claude-Code-Session-Id": header},
		}
		if enabled {
			info.ParamOverride = map[string]any{"operations": []any{map[string]any{
				"mode": "sync_fields", "from": rule, "to": "json:prompt_cache_key",
			}}}
		}
		request, err := common.DeepCopy(&req)
		require.NoError(t, err)
		converted, err := relayconvert.ConvertRequest(t.Context(), info, target, request)
		require.NoError(t, err)
		AppendRequestConversionFromRequest(info, converted.Value)
		if existing != "" {
			converted.Value.(*dto.GeneralOpenAIRequest).PromptCacheKey = existing
		}
		body, err := common.Marshal(converted.Value)
		require.NoError(t, err)
		out, err := ApplyParamOverrideWithRelayInfo(body, info)
		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, common.Unmarshal(out, &fields))
		got, _ := fields["prompt_cache_key"].(string)
		if got == "" {
			assert.NotContains(t, fields, "prompt_cache_key")
		}
		assert.NotContains(t, fields, "prompt_cache_options")
		assert.NotContains(t, fields, "cache_control")
		assert.Empty(t, GetEffectiveHeaderOverride(info))
		return got
	}
	const chat, responses types.RelayFormat = types.RelayFormatOpenAI, types.RelayFormatOpenAIResponses
	const session = `{"account_uuid":"a","session_id":"s-1"}`
	got := run(37, "", "client@example.test", "", chat, true, "")
	require.Regexp(t, "^[a-f0-9]{64}$", got)
	assert.Equal(t, got, run(37, "", "client@example.test", "", responses, true, ""))
	assert.NotEqual(t, got, run(38, "", "client@example.test", "", chat, true, ""))
	assert.NotEqual(t, got, run(37, "", "another-client", "", chat, true, ""))
	nested := run(37, "", session, "", responses, true, "")
	require.NotEmpty(t, nested)
	assert.Equal(t, nested, run(37, "s-1", "unrelated", "", chat, true, ""))
	assert.NotEqual(t, nested, run(37, "s-2", session, "", chat, true, ""))
	assert.Equal(t, "explicit", run(37, "s-2", session, "explicit", responses, true, ""))
	assert.Equal(t, "outbound", run(37, "s-2", session, "explicit", chat, true, "outbound"))
	assert.Empty(t, run(37, "s-2", session, "", chat, false, ""))
	assert.Empty(t, run(37, "s-2", session, "explicit", types.RelayFormatClaude, true, ""))
	for _, missing := range []string{"", "  ", `{"session_id":`, `{"session_id":""}`, `{"account_uuid":"a"}`} {
		assert.Empty(t, run(37, "", missing, "", chat, true, ""))
	}
}

func TestClaudePromptCacheRuleCannotReadArbitraryContextOrWriteHeaders(t *testing.T) {
	for _, spec := range [][2]string{
		{"context:user_id", "json:prompt_cache_key"},
		{"context:claude_prompt_cache_key", "header:session_id"},
		{"json:prompt_cache_key", "context:claude_prompt_cache_key"},
	} {
		_, err := ApplyParamOverride([]byte(`{}`), map[string]any{"operations": []any{
			map[string]any{"mode": "sync_fields", "from": spec[0], "to": spec[1]},
		}}, map[string]any{"user_id": 37})
		require.Error(t, err)
	}
}
