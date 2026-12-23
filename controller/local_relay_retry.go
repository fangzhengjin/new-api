package controller

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// The relay and task submission loops stay in relay.go next to the request
// handling they wrap. Everything only those loops use lives here, so an
// upstream change to that file meets as little local code as possible.

const maxRelayRetryTargets = 64

func recordRelayTarget(c *gin.Context, info *relaycommon.RelayInfo) bool {
	channelId := info.ChannelId
	if len(c.GetStringSlice("use_channel")) < maxRelayRetryTargets {
		service.AppendUsedChannel(c, channelId)
	} else {
		info.RetryTargetsTruncated = true
	}
	if len(info.RetryTargets) >= maxRelayRetryTargets {
		info.RetryTargetsTruncated = true
		return false
	}
	target := relaycommon.RelayRetryTarget{ChannelId: channelId}
	if info.ChannelIsMultiKey {
		keyIndex := info.ChannelMultiKeyIndex
		target.MultiKeyIndex = &keyIndex
	}
	info.RetryTargets = append(info.RetryTargets, target)
	return true
}

func recordRelayTargetError(c *gin.Context, info *relaycommon.RelayInfo, err *types.NewAPIError, targetRecorded bool) {
	// A request plugin's rejection is not a channel outcome; it must not be
	// attributed to the retry target the way an upstream error is.
	if !targetRecorded || err == nil || len(info.RetryTargets) == 0 ||
		err.GetErrorCode() == types.ErrorCodeRequestRejected || err.GetErrorCode() == types.ErrorCodeRequestPluginFailed {
		return
	}
	target := &info.RetryTargets[len(info.RetryTargets)-1]
	target.StatusCode = err.StatusCode
	errorText := err.MaskSensitiveError(common.UpstreamAddresses(c)...)
	if len(errorText) > common.LocalLogContentLimit {
		errorText = fmt.Sprintf("%s... [truncated, original_length=%d, limit=%d]", strings.ToValidUTF8(errorText[:common.LocalLogContentLimit], ""), len(errorText), common.LocalLogContentLimit)
	}
	target.Error = errorText
}

func acquireChannelConcurrency(c *gin.Context, info *relaycommon.RelayInfo) (func() error, *types.NewAPIError) {
	settings := info.ChannelSetting
	originalRequest := c.Request
	limitedCtx, release, err := service.AcquireChannelConcurrency(
		originalRequest.Context(),
		info.ChannelId,
		settings.MaxConcurrency,
		time.Duration(settings.ConcurrencyWaitTimeout())*time.Second,
	)
	if err != nil {
		return nil, newChannelConcurrencyError(err)
	}
	c.Request = originalRequest.WithContext(limitedCtx)

	return func() error {
		cause := context.Cause(limitedCtx)
		c.Request = originalRequest
		release()
		if errors.Is(cause, service.ErrChannelConcurrencyUnavailable) {
			return cause
		}
		return nil
	}, nil
}

func shouldSurfaceConcurrencyCleanupError(attemptSucceeded bool, cleanupErr error) bool {
	return cleanupErr != nil && !attemptSucceeded
}

func newChannelConcurrencyError(err error) *types.NewAPIError {
	statusCode := http.StatusServiceUnavailable
	errorCode := types.ErrorCodeChannelConcurrencyUnavailable
	if errors.Is(err, service.ErrChannelConcurrencyLimit) {
		statusCode = http.StatusTooManyRequests
		errorCode = types.ErrorCodeChannelConcurrencyLimit
	}
	return types.NewErrorWithStatusCode(
		err,
		errorCode,
		statusCode,
		types.ErrOptionWithSkipRetry(),
		types.ErrOptionWithNoRecordErrorLog(),
	)
}

func setupNextMultiKeyTarget(c *gin.Context, channel *model.Channel, modelName string, retryParam *service.RetryParam) *types.NewAPIError {
	keyIndex := common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
	retryParam.ExcludeTarget(channel.Id, true, keyIndex)
	return middleware.SetupContextForSelectedChannel(c, channel, modelName, retryParam.ExcludedKeyIndexes(channel.Id))
}

// relayTarget is what one failed attempt makes a retry loop do next.
type relayTarget int

const (
	// relayTargetStop ends the request with the last error.
	relayTargetStop relayTarget = iota
	// relayTargetSameKey waits for the backoff, then retries on the current key.
	relayTargetSameKey
	// relayTargetNextKey retries at once on an unused key of the same channel.
	relayTargetNextKey
	// relayTargetAdvanceChannel leaves the channel and selects another one.
	relayTargetAdvanceChannel
)

// relayFailurePlan is the decision for one failed attempt, made before
// anything runs.
type relayFailurePlan struct {
	// canRetry leaves budget for another attempt on the current key.
	canRetry bool
	// exhausted marks a retryable error whose budget is spent.
	exhausted bool
	// rotateKey marks an upstream answer that belongs to the key, on a
	// multi-key channel.
	rotateKey bool
	// advance marks the channel as failed for this request.
	advance bool
}

func planRelayFailure(c *gin.Context, channel *model.Channel, err *types.NewAPIError, attempt int, retryable bool) relayFailurePlan {
	plan := relayFailurePlan{
		canRetry:  retryable && attempt < common.RetryTimes,
		exhausted: retryable && attempt >= common.RetryTimes,
		rotateKey: retryable && isKeyLevelRelayError(err) && common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey),
	}
	plan.advance = shouldAdvanceRelayTarget(c, err, channel.GetAutoBan(), plan.canRetry, plan.exhausted)
	return plan
}

// nextRelayTarget closes one failed attempt for the relay and the task
// submission loop. retryable is the error classification without the attempt
// budget. A key-level failure moves a multi-key channel to an unused key
// first: that attempt spends no retry budget and waits no backoff, and the
// channel counts as failed only once every key was tried. Any other error
// spends the channel's retry budget on the current key.
func nextRelayTarget(c *gin.Context, channel *model.Channel, relayInfo *relaycommon.RelayInfo, retryParam *service.RetryParam, err *types.NewAPIError, attempt int, retryable bool) (relayTarget, types.ChannelError) {
	plan := planRelayFailure(c, channel, err, attempt, retryable)
	channelError := currentChannelError(c, channel)
	service.ProcessChannelErrorForAttempt(c, channelError, err, relayInfo, plan.rotateKey || plan.advance)

	if plan.rotateKey {
		setupErr := setupNextMultiKeyTarget(c, channel, relayInfo.OriginModelName, retryParam)
		if setupErr == nil {
			return relayTargetNextKey, channelError
		}
		logger.LogInfo(c, fmt.Sprintf("multi-key channel #%d has no remaining retry target: %s", channel.Id, setupErr.Error()))
		return relayTargetAdvanceChannel, channelError
	}
	if !plan.canRetry {
		if plan.advance {
			return relayTargetAdvanceChannel, channelError
		}
		return relayTargetStop, channelError
	}
	return relayTargetSameKey, channelError
}

// isKeyLevelRelayError reports a failure that belongs to the key that sent the
// request, so another key of the same channel can still succeed: the upstream
// rejected that key or rate limited it, or new-api found the key unusable
// itself, as a key in the wrong format or a plugin credential that needs a new
// login.
func isKeyLevelRelayError(err *types.NewAPIError) bool {
	if err.GetErrorCode() == types.ErrorCodeChannelInvalidKey || errors.Is(err, service.ErrPluginCredentialNeedsLogin) {
		return true
	}
	if service.RelayErrorSource(err) != "upstream" {
		return false
	}
	switch err.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return false
}

// shouldRetry keeps the retry decision in one service authority so the HTTP,
// task and websocket paths share it. It classifies the failure only; the
// attempt budget is applied by nextRelayTarget.
func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError) bool {
	return service.DecideRelayRetry(c, openaiErr, 1).Action == "retry"
}

func taskRelayAttemptDecision(c *gin.Context, err *taskdto.TaskError, attempt int, retryTimes int) (canRetry bool, targetExhausted bool) {
	retryable := shouldRetryTaskRelay(c, err)
	return retryable && attempt < retryTimes, retryable && attempt >= retryTimes
}

func shouldAdvanceRelayTarget(c *gin.Context, err *types.NewAPIError, autoBan bool, canRetry bool, exhausted bool) bool {
	if relayCanceled(c, err) {
		return false
	}
	if exhausted {
		return true
	}
	return !canRetry && autoBan &&
		!service.ShouldSkipRetryAfterChannelAffinityFailure(c) &&
		service.ShouldDisableChannel(err)
}

// relayCanceled reports a client-driven cancellation, either through the request
// context or an unwrapped context.Canceled on the error itself.
func relayCanceled(c *gin.Context, err error) bool {
	return service.RelayRequestCanceled(c) || errors.Is(err, context.Canceled)
}

func shouldRecordRelayFailure(c *gin.Context, err *types.NewAPIError) bool {
	return err != nil && !relayCanceled(c, err)
}

const (
	relayRetryBaseDelay = 200 * time.Millisecond
	relayRetryMaxDelay  = 2 * time.Second
)

// relayRetryDelay adds bounded jitter so concurrent failures do not retry in lockstep.
func relayRetryDelay(failedAttempt int) time.Duration {
	delay := relayRetryBaseDelay
	for i := 0; i < failedAttempt && delay < relayRetryMaxDelay; i++ {
		delay = min(delay*2, relayRetryMaxDelay)
	}
	jitterLimit := min(delay/4, relayRetryMaxDelay/5)
	delay = min(delay, relayRetryMaxDelay-jitterLimit)
	return delay + time.Duration(rand.Int64N(int64(jitterLimit)+1))
}

func waitRelayRetryBackoff(ctx context.Context, failedAttempt int) bool {
	timer := time.NewTimer(relayRetryDelay(failedAttempt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func currentChannelError(c *gin.Context, channel *model.Channel) types.ChannelError {
	return *types.NewChannelError(
		channel.Id,
		channel.Type,
		channel.Name,
		common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey),
		common.GetContextKeyString(c, constant.ContextKeyChannelKey),
		channel.GetAutoBan(),
	)
}
