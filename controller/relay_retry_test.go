package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrencyCleanupDoesNotReplaceSuccessfulUpstreamResult(t *testing.T) {
	cleanupErr := service.ErrChannelConcurrencyUnavailable
	assert.False(t, shouldSurfaceConcurrencyCleanupError(true, cleanupErr))
	assert.True(t, shouldSurfaceConcurrencyCleanupError(false, cleanupErr))
	assert.False(t, shouldSurfaceConcurrencyCleanupError(false, nil))
}

// newRetryTargetFixture leaves the request on the first attempt of a channel,
// the way SetupContextForSelectedChannel does.
func newRetryTargetFixture(t *testing.T, keys string) (*gin.Context, *model.Channel, *service.RetryParam, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	channel := &model.Channel{
		Id:   12,
		Name: "retry-target",
		Key:  keys,
		ChannelInfo: model.ChannelInfo{
			IsMultiKey:   strings.Contains(keys, "\n"),
			MultiKeySize: len(strings.Split(keys, "\n")),
			MultiKeyMode: constant.MultiKeyModeRandom,
		},
	}
	if setupErr := middleware.SetupContextForSelectedChannel(c, channel, "gpt-test"); setupErr != nil {
		t.Fatalf("setup failed: code=%s status=%d message=%q", setupErr.GetErrorCode(), setupErr.StatusCode, setupErr.Error())
	}
	return c, channel, &service.RetryParam{Ctx: c}, &relaycommon.RelayInfo{OriginModelName: "gpt-test"}
}

func currentRetryKey(c *gin.Context) string {
	return common.GetContextKeyString(c, constant.ContextKeyChannelKey)
}

// A key-level failure moves a multi-key channel to an unused key. The rotation
// is not a retry, so an empty or spent budget does not stop it. Only after
// every key was tried does the channel count as failed.
func TestNextRelayTargetRotatesKeysOutsideRetryBudget(t *testing.T) {
	previousRetryTimes := common.RetryTimes
	t.Cleanup(func() { common.RetryTimes = previousRetryTimes })

	for _, tt := range []struct {
		name    string
		status  int
		err     *types.NewAPIError // a key new-api found unusable itself
		retries int
		attempt int
	}{
		{name: "unauthorized without budget", status: http.StatusUnauthorized},
		{name: "forbidden without budget", status: http.StatusForbidden},
		{name: "rate limited without budget", status: http.StatusTooManyRequests},
		{name: "rate limited with spent budget", status: http.StatusTooManyRequests, retries: 1, attempt: 1},
		{name: "key in the wrong format", err: types.NewError(errors.New("invalid auth"), types.ErrorCodeChannelInvalidKey)},
		{name: "plugin credential needs a new login", err: types.NewError(service.ErrPluginCredentialNeedsLogin, types.ErrorCodeDoRequestFailed)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			common.RetryTimes = tt.retries
			c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b\nkey-c")
			err := tt.err
			if err == nil {
				err = types.NewOpenAIError(errors.New("key rejected"), types.ErrorCodeBadResponseStatusCode, tt.status)
			}
			tried := map[string]bool{currentRetryKey(c): true}

			for range 2 {
				next, _ := nextRelayTarget(c, channel, info, retryParam, err, tt.attempt, shouldRetry(c, err))
				assert.Equal(t, relayTargetNextKey, next)
				key := currentRetryKey(c)
				assert.False(t, tried[key], "a key must not be tried twice in one request")
				tried[key] = true
			}
			next, _ := nextRelayTarget(c, channel, info, retryParam, err, tt.attempt, shouldRetry(c, err))
			assert.Equal(t, relayTargetAdvanceChannel, next)
			assert.Len(t, tried, 3)
			assert.Len(t, retryParam.ExcludedKeyIndexes(channel.Id), 3)
		})
	}
}

// A single-key channel has nothing to rotate to: a key-level answer spends the
// channel at once when the budget is empty, and retries the same key otherwise.
func TestNextRelayTargetKeepsSingleKeyChannel(t *testing.T) {
	previousRetryTimes := common.RetryTimes
	t.Cleanup(func() { common.RetryTimes = previousRetryTimes })
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a")
	err := types.NewOpenAIError(errors.New("key rejected"), types.ErrorCodeBadResponseStatusCode, http.StatusUnauthorized)

	common.RetryTimes = 1
	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetSameKey, next)
	assert.Equal(t, "key-a", currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))

	common.RetryTimes = 0
	next, _ = nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetAdvanceChannel, next)
	assert.Equal(t, "key-a", currentRetryKey(c))
	assert.True(t, shouldRecordRelayFailure(c, err))
}

// Other upstream failures are not about the key, so the channel spends its
// retry budget on the current key instead of rotating.
func TestNextRelayTargetDoesNotRotateForOtherUpstreamFailures(t *testing.T) {
	previousRetryTimes := common.RetryTimes
	common.RetryTimes = 1
	t.Cleanup(func() { common.RetryTimes = previousRetryTimes })
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b")
	firstKey := currentRetryKey(c)
	err := types.NewOpenAIError(errors.New("temporary upstream failure"), types.ErrorCodeBadResponseStatusCode, http.StatusInternalServerError)

	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetSameKey, next)
	assert.Equal(t, firstKey, currentRetryKey(c))

	next, _ = nextRelayTarget(c, channel, info, retryParam, err, 1, shouldRetry(c, err))
	assert.Equal(t, relayTargetAdvanceChannel, next)
	assert.Equal(t, firstKey, currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))
}

func TestRecordRelayTargetCapturesOrderedKeysAndMaskedErrors(t *testing.T) {
	originalDebugEnabled := common.DebugEnabled
	common.DebugEnabled = true
	t.Cleanup(func() { common.DebugEnabled = originalDebugEnabled })
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelId:            2,
		ChannelIsMultiKey:    true,
		ChannelMultiKeyIndex: 3,
	}}

	recorded := recordRelayTarget(c, info)
	require.True(t, recorded)
	errorMessage := "api_key:secret " + strings.Repeat("x", common.LocalLogContentLimit+100)
	recordRelayTargetError(c, info, types.NewOpenAIError(errors.New(errorMessage), types.ErrorCodeBadResponseStatusCode, http.StatusTooManyRequests), recorded)
	info.ChannelMultiKeyIndex = 7
	require.True(t, recordRelayTarget(c, info))

	require.Len(t, info.RetryTargets, 2)
	assert.Equal(t, []string{"2", "2"}, c.GetStringSlice("use_channel"))
	assert.Equal(t, 3, *info.RetryTargets[0].MultiKeyIndex)
	assert.Equal(t, http.StatusTooManyRequests, info.RetryTargets[0].StatusCode)
	assert.Contains(t, info.RetryTargets[0].Error, "api_key:***")
	assert.NotContains(t, info.RetryTargets[0].Error, "secret")
	assert.Contains(t, info.RetryTargets[0].Error, "[truncated")
	assert.Less(t, len(info.RetryTargets[0].Error), len(errorMessage))
	assert.Equal(t, 7, *info.RetryTargets[1].MultiKeyIndex)
	assert.Zero(t, info.RetryTargets[1].StatusCode)
}

// The retry target error is written to the admin-only log field, but a custom
// upstream address the administrator configured is still masked there: the
// addresses recorded for this request are passed to the masker. A transport
// failure never reaches the masker, because upstream redaction replaces it
// with the generic network message, so the sample is a plain rejection.
func TestRecordRelayTargetErrorMasksConfiguredUpstreamAddress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://upstream.example.com")
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2}}
	require.True(t, recordRelayTarget(c, info))

	recordRelayTargetError(c, info, types.NewOpenAIError(
		errors.New(`upstream rejected the request at https://upstream.example.com/v1/chat/completions: model not found`),
		types.ErrorCodeBadResponseStatusCode,
		http.StatusBadGateway,
	), true)

	require.Len(t, info.RetryTargets, 1)
	errorText := info.RetryTargets[0].Error
	assert.NotContains(t, errorText, "upstream.example.com")
	assert.Contains(t, errorText, "***")
}

func TestRecordRelayTargetMarksBoundedChainAsTruncated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 2}}

	for range maxRelayRetryTargets {
		require.True(t, recordRelayTarget(c, info))
	}
	require.False(t, recordRelayTarget(c, info))

	assert.Len(t, info.RetryTargets, maxRelayRetryTargets)
	assert.Len(t, c.GetStringSlice("use_channel"), maxRelayRetryTargets)
	assert.True(t, info.RetryTargetsTruncated)
}

func TestSetupNextMultiKeyTargetRotatesWithoutReuse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
	common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, 0)
	channel := &model.Channel{
		Id:   12,
		Name: "multi-key",
		Key:  "key-a\nkey-b\nkey-c\nkey-d",
		ChannelInfo: model.ChannelInfo{
			IsMultiKey:   true,
			MultiKeySize: 4,
			MultiKeyMode: constant.MultiKeyModeRandom,
		},
	}
	retryParam := &service.RetryParam{Ctx: c}

	seen := map[int]struct{}{0: {}}
	for range 3 {
		require.Nil(t, setupNextMultiKeyTarget(c, channel, "gpt-test", retryParam))
		keyIndex := common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
		assert.NotContains(t, seen, keyIndex)
		seen[keyIndex] = struct{}{}
	}
	assert.Len(t, seen, 4)
	assert.Len(t, retryParam.ExcludedKeyIndexes(channel.Id), 3)
}

func TestSetupNextMultiKeyTargetReportsExhaustedKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
	common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, 0)
	channel := &model.Channel{
		Id:   12,
		Name: "multi-key",
		Key:  "key-a",
		ChannelInfo: model.ChannelInfo{
			IsMultiKey:   true,
			MultiKeySize: 1,
			MultiKeyMode: constant.MultiKeyModeRandom,
		},
	}
	retryParam := &service.RetryParam{Ctx: c}

	setupErr := setupNextMultiKeyTarget(c, channel, "gpt-test", retryParam)
	require.NotNil(t, setupErr)
	assert.Equal(t, types.ErrorCodeChannelNoAvailableKey, setupErr.GetErrorCode())
	assert.Contains(t, retryParam.ExcludedKeyIndexes(channel.Id), 0)
}

// With no retry budget, one retryable failure that is not about the key spends
// the channel.
func TestNextRelayTargetWithZeroRetriesAdvancesAfterOneAttempt(t *testing.T) {
	previousRetryTimes := common.RetryTimes
	common.RetryTimes = 0
	t.Cleanup(func() { common.RetryTimes = previousRetryTimes })
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a")
	err := types.NewOpenAIError(errors.New("temporary upstream failure"), types.ErrorCodeBadResponseStatusCode, http.StatusInternalServerError)

	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetAdvanceChannel, next)
}

// A non-retryable answer ends the request on a multi-key channel too: no key
// is rotated and no other channel is tried.
func TestNextRelayTargetStopsForNonRetryableError(t *testing.T) {
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b")
	key := currentRetryKey(c)
	err := types.NewOpenAIError(errors.New("invalid request"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest)

	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetStop, next)
	assert.Equal(t, key, currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))
}

// 渠道并发饱和错误走无 channel: 前缀错误码 + SkipRetry：判定为终止，
// 不重试也不换目标，自动禁用开启时也不触发禁用驱动的换目标。
// 锁定的正是这个分类契约，防止饱和错误被改成渠道类后开始在渠道间轮换。
func TestChannelConcurrencyErrorDoesNotRetryOrAdvance(t *testing.T) {
	previousDisableEnabled := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousDisableEnabled })
	err := newChannelConcurrencyError(service.ErrChannelConcurrencyLimit)
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b")
	key := currentRetryKey(c)

	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetStop, next)
	// The status is 429, but the answer is new-api's own: no key is rotated.
	assert.Equal(t, key, currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))
	assert.False(t, service.ShouldDisableChannel(err))
}

func TestRelayTargetDecisionMatrix(t *testing.T) {
	originalDisableEnabled := common.AutomaticDisableChannelEnabled
	originalRetryRanges := operation_setting.AutomaticRetryStatusCodeRanges
	originalDisableRanges := operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled = originalDisableEnabled
		operation_setting.AutomaticRetryStatusCodeRanges = originalRetryRanges
		operation_setting.AutomaticDisableStatusCodeRanges = originalDisableRanges
	})
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticRetryStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 500, End: 501}}
	operation_setting.AutomaticDisableStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 501, End: 502}}

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	tests := []struct {
		name          string
		status        int
		wantExhausted bool
		wantAdvance   bool
		wantDisable   bool
	}{
		{name: "retry and disable", status: 501, wantExhausted: true, wantAdvance: true, wantDisable: true},
		{name: "retry only", status: 500, wantExhausted: true, wantAdvance: true, wantDisable: false},
		{name: "disable only", status: 502, wantAdvance: true, wantDisable: true},
		{name: "neither", status: 400},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := types.NewOpenAIError(errors.New(tt.name), types.ErrorCodeBadResponseStatusCode, tt.status)
			channel := &model.Channel{AutoBan: common.GetPointer(1)}
			plan := planRelayFailure(c, channel, err, 1, shouldRetry(c, err))
			assert.False(t, plan.canRetry)
			assert.Equal(t, tt.wantExhausted, plan.exhausted)
			assert.Equal(t, tt.wantAdvance, plan.advance)
			assert.Equal(t, tt.wantDisable, plan.advance && service.ShouldDisableChannel(err))
			assert.False(t, plan.rotateKey)
		})
	}
}

func TestTaskRelayPinnedMultiKeyExhaustionDoesNotSelectAnotherChannel(t *testing.T) {
	originalDB := model.DB
	originalRetryTimes := common.RetryTimes
	originalRetryRanges := operation_setting.AutomaticRetryStatusCodeRanges
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRedisEnabled := common.RedisEnabled
	originalErrorLogEnabled := constant.ErrorLogEnabled
	t.Cleanup(func() {
		common.RetryTimes = originalRetryTimes
		operation_setting.AutomaticRetryStatusCodeRanges = originalRetryRanges
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RedisEnabled = originalRedisEnabled
		constant.ErrorLogEnabled = originalErrorLogEnabled
		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&model.Channel{}) && originalDB.Migrator().HasTable(&model.Ability{}) {
			model.InitChannelCache()
		}
	})
	common.RetryTimes = 1
	operation_setting.AutomaticRetryStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: http.StatusUnauthorized, End: http.StatusUnauthorized}}
	common.MemoryCacheEnabled = true
	common.RedisEnabled = false
	constant.ErrorLogEnabled = false
	events := []string{}
	database := setupTaskSubmissionDatabase(t, false, &events)
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.Ability{}))
	autoBan := 0
	// A key-level answer is what makes a multi-key channel move on, so the
	// channel counts as failed only after its keys were tried.
	first := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "pinned", Key: "test-key-a", Status: common.ChannelStatusEnabled,
		Group: "default", Models: "plugin-model", AutoBan: &autoBan,
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 1, MultiKeyMode: constant.MultiKeyModeRandom},
	}
	second := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "another channel", Key: "test-key-b", Status: common.ChannelStatusEnabled,
		Group: "default", Models: "plugin-model", AutoBan: &autoBan,
	}
	require.NoError(t, database.Create(first).Error)
	require.NoError(t, database.Create(second).Error)
	require.NoError(t, database.Create(&model.Ability{Group: "default", Model: "plugin-model", ChannelId: second.Id, Enabled: true}).Error)
	model.InitChannelCache()
	selection := &service.RetryParam{Ctx: taskSubmissionTestContext(), TokenGroup: "default", ModelName: "plugin-model"}
	selection.ExcludeChannel(first.Id)
	available, _, err := service.CacheGetRandomSatisfiedChannel(selection)
	require.NoError(t, err)
	require.NotNil(t, available)
	require.Equal(t, second.Id, available.Id, "the fallback must be selectable after the first channel is exhausted")

	for _, pinned := range []bool{false, true} {
		name := "unpinned selects fallback"
		wantAttempts := []int{first.Id, second.Id}
		if pinned {
			name = "pinned stops after exhausted key"
			wantAttempts = []int{first.Id}
		}
		t.Run(name, func(t *testing.T) {
			c := taskSubmissionTestContext()
			if pinned {
				service.GetChannelConstraints(c).AddPin(taskdto.ChannelPin{
					ChannelId: first.Id, Source: taskdto.PinSourceOriginTask, Rank: taskdto.PinRankOriginTask, RetryMode: taskdto.PinRetrySameChannel,
				})
			}
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, first, "plugin-model"))
			info := taskSubmissionRelayInfo(nil)
			info.TokenGroup = "default"
			info.LockedChannel = nil
			info.ChannelMeta = nil
			attempted := []int{}
			outcome, taskErr := executeTaskSubmissionWith(c, info, func(_ *gin.Context, attemptInfo *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError) {
				attempted = append(attempted, attemptInfo.ChannelId)
				return nil, &taskdto.TaskError{Error: errors.New("upstream rejected the key"), StatusCode: http.StatusUnauthorized, LocalError: attemptInfo.ChannelId == second.Id}
			})
			require.NotNil(t, taskErr)
			assert.Nil(t, outcome)
			assert.Equal(t, wantAttempts, attempted)
		})
	}
}

func TestRelayDisableOnlyRequiresChannelAutoBan(t *testing.T) {
	originalDisableEnabled := common.AutomaticDisableChannelEnabled
	originalDisableRanges := operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled = originalDisableEnabled
		operation_setting.AutomaticDisableStatusCodeRanges = originalDisableRanges
	})
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticDisableStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 502, End: 502}}

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	err := types.NewOpenAIError(errors.New("disable only"), types.ErrorCodeBadResponseStatusCode, 502)
	assert.False(t, shouldAdvanceRelayTarget(c, err, false, false, false))
	common.AutomaticDisableChannelEnabled = false
	assert.False(t, shouldAdvanceRelayTarget(c, err, true, false, false))
}

func TestRelayDisableOnlyRespectsAffinityHardStop(t *testing.T) {
	originalDisableEnabled := common.AutomaticDisableChannelEnabled
	originalDisableRanges := operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled = originalDisableEnabled
		operation_setting.AutomaticDisableStatusCodeRanges = originalDisableRanges
	})
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticDisableStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 502, End: 502}}

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("channel_affinity_skip_retry_on_failure", true)
	err := types.NewOpenAIError(errors.New("disable only"), types.ErrorCodeBadResponseStatusCode, 502)
	assert.False(t, shouldAdvanceRelayTarget(c, err, true, false, false))
}

func TestRelayCancellationIsHardStop(t *testing.T) {
	originalDisableEnabled := common.AutomaticDisableChannelEnabled
	originalDisableRanges := operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled = originalDisableEnabled
		operation_setting.AutomaticDisableStatusCodeRanges = originalDisableRanges
	})
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticDisableStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 500, End: 500}}

	gin.SetMode(gin.TestMode)
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b")
	requestCtx, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(requestCtx)
	cancel()
	key := currentRetryKey(c)
	err := types.NewOpenAIError(context.Canceled, types.ErrorCodeDoRequestFailed, http.StatusUnauthorized)

	// The status is a key-level 401, but the client is gone: nothing is tried.
	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetStop, next)
	assert.Equal(t, key, currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))
	assert.False(t, shouldRetryTaskRelay(c, &taskdto.TaskError{Error: context.Canceled, StatusCode: http.StatusInternalServerError}))
	assert.False(t, shouldRecordRelayFailure(c, err))
	respondTaskError(c, &taskdto.TaskError{Error: context.Canceled, StatusCode: http.StatusInternalServerError})
	assert.False(t, c.Writer.Written())
}

func TestRelayUpstreamCancellationIsHardStop(t *testing.T) {
	c, channel, retryParam, info := newRetryTargetFixture(t, "key-a\nkey-b")
	key := currentRetryKey(c)
	err := types.NewError(context.Canceled, types.ErrorCodeDoRequestFailed)

	next, _ := nextRelayTarget(c, channel, info, retryParam, err, 0, shouldRetry(c, err))
	assert.Equal(t, relayTargetStop, next)
	assert.Equal(t, key, currentRetryKey(c))
	assert.Empty(t, retryParam.ExcludedKeyIndexes(channel.Id))
	assert.False(t, shouldRetryTaskRelay(c, &taskdto.TaskError{Error: context.Canceled, StatusCode: http.StatusInternalServerError}))
	assert.False(t, shouldRecordRelayFailure(c, err))
}

func TestRelayRetryDelayUsesBoundedExponentialBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		min     time.Duration
		max     time.Duration
	}{
		{attempt: 0, min: 200 * time.Millisecond, max: 250 * time.Millisecond},
		{attempt: 1, min: 400 * time.Millisecond, max: 500 * time.Millisecond},
		{attempt: 2, min: 800 * time.Millisecond, max: time.Second},
		{attempt: 3, min: 1600 * time.Millisecond, max: 2 * time.Second},
		{attempt: 4, min: 1600 * time.Millisecond, max: 2 * time.Second},
	}

	for _, tt := range tests {
		delay := relayRetryDelay(tt.attempt)
		assert.GreaterOrEqual(t, delay, tt.min)
		assert.LessOrEqual(t, delay, tt.max)
	}
}

func TestWaitRelayRetryBackoffStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	assert.False(t, waitRelayRetryBackoff(ctx, 0))
}

func TestTaskRelayAttemptDecisionMatchesRelayExhaustion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	err := &taskdto.TaskError{Error: errors.New("temporary upstream failure"), StatusCode: http.StatusInternalServerError}

	canRetry, exhausted := taskRelayAttemptDecision(c, err, 1, 1)
	assert.False(t, canRetry)
	assert.True(t, exhausted)
}

func TestTaskRelayAttemptDecisionDoesNotRetryLocalServerError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	err := &taskdto.TaskError{
		Error:      errors.New("local failure"),
		StatusCode: http.StatusInternalServerError,
		LocalError: true,
	}

	canRetry, exhausted := taskRelayAttemptDecision(c, err, 0, 2)
	assert.False(t, canRetry)
	assert.False(t, exhausted)
}

func TestTaskRelayRetryClassificationMatchesConfiguredRelayStatuses(t *testing.T) {
	originalRetryRanges := operation_setting.AutomaticRetryStatusCodeRanges
	t.Cleanup(func() { operation_setting.AutomaticRetryStatusCodeRanges = originalRetryRanges })
	operation_setting.AutomaticRetryStatusCodeRanges = []operation_setting.StatusCodeRange{
		{Start: 200, End: 200},
		{Start: 429, End: 429},
		{Start: 500, End: 501},
	}

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, status := range []int{0, 200, 400, 429, 500, 501, 502, 600} {
		relayErr := types.NewOpenAIError(errors.New("relay"), types.ErrorCodeBadResponseStatusCode, status)
		taskErr := &taskdto.TaskError{Error: errors.New("task"), StatusCode: status}
		assert.Equal(t, shouldRetry(c, relayErr), shouldRetryTaskRelay(c, taskErr), "status %d", status)
	}
}

// The task submission loop runs the key rule against the channel cache: a
// multi-key channel spends its keys before the request moves on, with no
// retry budget, and the key after a rejected one can still make the request
// succeed. The upstream rejects the first rejectedKeys distinct keys it meets,
// so the random choice of the first key does not matter.
func TestTaskSubmissionTriesEveryKeyBeforeSwitchingChannel(t *testing.T) {
	originalDB := model.DB
	originalRetryTimes := common.RetryTimes
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRedisEnabled := common.RedisEnabled
	originalErrorLogEnabled := constant.ErrorLogEnabled
	t.Cleanup(func() {
		common.RetryTimes = originalRetryTimes
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RedisEnabled = originalRedisEnabled
		constant.ErrorLogEnabled = originalErrorLogEnabled
		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&model.Channel{}) && originalDB.Migrator().HasTable(&model.Ability{}) {
			model.InitChannelCache()
		}
	})
	// The accepted submission is settled and logged, which needs the tables of
	// the billing fixture rather than the task row alone.
	database := setupTaskBillingDatabase(t)
	require.NoError(t, database.AutoMigrate(&model.Ability{}))
	t.Cleanup(func() { require.NoError(t, database.Migrator().DropTable(&model.Ability{})) })
	common.MemoryCacheEnabled = true
	constant.ErrorLogEnabled = false
	autoBan := 0
	first := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "multi-key", Key: "key-a\nkey-b\nkey-c", Status: common.ChannelStatusEnabled,
		Group: "default", Models: "plugin-model", AutoBan: &autoBan,
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyMode: constant.MultiKeyModeRandom},
	}
	second := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "another channel", Key: "other-key", Status: common.ChannelStatusEnabled,
		Group: "default", Models: "plugin-model", AutoBan: &autoBan,
	}
	require.NoError(t, database.Create(first).Error)
	require.NoError(t, database.Create(second).Error)
	require.NoError(t, database.Create(&model.Ability{Group: "default", Model: "plugin-model", ChannelId: second.Id, Enabled: true}).Error)
	model.InitChannelCache()

	for _, tt := range []struct {
		name         string
		retries      int
		status       int
		rejectedKeys int // distinct keys of the first channel the upstream rejects
		wantAttempts int // attempts made on the first channel
		wantKeys     int // distinct keys tried on the first channel
		wantChannels []int
	}{
		{
			name: "the next key is accepted", status: http.StatusUnauthorized, rejectedKeys: 1,
			wantAttempts: 2, wantKeys: 2, wantChannels: []int{first.Id, first.Id},
		},
		{
			name: "every key is rejected", status: http.StatusUnauthorized, rejectedKeys: 3,
			wantAttempts: 3, wantKeys: 3, wantChannels: []int{first.Id, first.Id, first.Id, second.Id},
		},
		{
			name: "server error does not rotate keys", status: http.StatusInternalServerError, rejectedKeys: 3,
			wantAttempts: 1, wantKeys: 1, wantChannels: []int{first.Id, second.Id},
		},
		{
			name: "server error retries the same key within budget", status: http.StatusInternalServerError, rejectedKeys: 3, retries: 1,
			wantAttempts: 2, wantKeys: 1, wantChannels: []int{first.Id, first.Id, second.Id},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			common.RetryTimes = tt.retries
			c := taskSubmissionTestContext()
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, first, "plugin-model"))
			info := taskSubmissionRelayInfo(&taskSubmissionTestBilling{events: new([]string)})
			info.TokenGroup = "default"
			info.LockedChannel = nil
			info.ChannelMeta = nil
			var keys []string
			var channels []int
			rejected := map[string]bool{}
			outcome, taskErr := executeTaskSubmissionWith(c, info, func(attemptCtx *gin.Context, attemptInfo *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError) {
				key := common.GetContextKeyString(attemptCtx, constant.ContextKeyChannelKey)
				keys = append(keys, key)
				channels = append(channels, attemptInfo.ChannelId)
				if attemptInfo.ChannelId == second.Id {
					return nil, &taskdto.TaskError{Error: errors.New("fallback channel failure"), StatusCode: http.StatusInternalServerError, LocalError: true}
				}
				if !rejected[key] && len(rejected) < tt.rejectedKeys {
					rejected[key] = true
				}
				if rejected[key] {
					return nil, &taskdto.TaskError{Error: errors.New("upstream failure"), StatusCode: tt.status}
				}
				return &relay.TaskSubmitResult{UpstreamTaskID: "upstream_private", Platform: constant.TaskPlatform("plugin")}, nil
			})

			assert.Equal(t, tt.wantChannels, channels)
			require.Len(t, keys, len(tt.wantChannels))
			distinct := map[string]bool{}
			for _, key := range keys[:tt.wantAttempts] {
				distinct[key] = true
			}
			assert.Len(t, distinct, tt.wantKeys)
			if tt.wantAttempts == len(tt.wantChannels) {
				assert.Nil(t, taskErr)
				assert.NotNil(t, outcome)
				return
			}
			require.NotNil(t, taskErr)
			assert.Nil(t, outcome)
			assert.Equal(t, "other-key", keys[len(keys)-1], "the request moves on to the next channel")
		})
	}
}

// The relay loop gives the key rule to a plain HTTP request: with no retry
// budget, a key the upstream rejects is left for another key of the same
// channel, and the request succeeds there.
func TestRelayTriesNextKeyOfMultiKeyChannelWithoutRetryBudget(t *testing.T) {
	previousRetryTimes := common.RetryTimes
	previousDisableEnabled := common.AutomaticDisableChannelEnabled
	common.RetryTimes = 0
	common.AutomaticDisableChannelEnabled = false
	t.Cleanup(func() {
		common.RetryTimes = previousRetryTimes
		common.AutomaticDisableChannelEnabled = previousDisableEnabled
	})
	fixture := newResponsesWSBillingTest(t, `tier("request", fixed(0.002))`, func(*websocket.Conn, *http.Request) {})
	var mutex sync.Mutex
	var keys []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		keys = append(keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		first := len(keys) == 1
		mutex.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if first {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":{"type":"invalid_api_key","code":"invalid_api_key","message":"test rejection"}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"completed","status":"completed","usage":{"input_tokens":1000,"output_tokens":1,"total_tokens":1001}}`)
	}))
	t.Cleanup(upstream.Close)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("name = ?", "responses-ws-upstream").Update("base_url", upstream.URL).Error)

	request, err := http.NewRequest(http.MethodPost, fixture.gatewayURL+"/v1/responses", strings.NewReader(`{"model":"ws-billing","input":"hello"}`))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer sk-"+fixture.token.Key)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	select {
	case <-fixture.httpDone:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP request did not finish")
	}
	fixture.closeAndWait(t)

	assert.Equal(t, http.StatusOK, response.StatusCode, "body: %s", body)
	mutex.Lock()
	tried := append([]string(nil), keys...)
	mutex.Unlock()
	require.Len(t, tried, 2, "keys tried: %v", tried)
	assert.NotEqual(t, tried[0], tried[1], "a rejected key must not be tried twice")
	assert.ElementsMatch(t, []string{"upstream-first", "upstream-second"}, tried)
}
