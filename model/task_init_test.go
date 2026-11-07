package model

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// InitTask persists the submission key for every channel type: multi-key
// channels may hold keys of different upstream accounts, and the task must
// keep polling with the single key that submitted it. A task plugin channel's
// credential line is the exception: the channel replaces it when it expires,
// so the task keeps only the account that submitted it.
func TestInitTaskPersistsSubmissionKeyForAllChannelTypes(t *testing.T) {
	channelTypes := []int{
		constant.ChannelTypeGemini,
		constant.ChannelTypeVertexAi,
		constant.ChannelTypeNewAPI,
		constant.ChannelTypeKling,
		constant.ChannelTypeTaskPlugin,
	}
	for _, channelType := range channelTypes {
		relayInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: channelType,
			ApiKey:      "sk-submit",
		}}
		task := InitTask(constant.TaskPlatform("kling"), relayInfo)
		assert.Equal(t, "sk-submit", task.PrivateData.Key, "channel type %d should persist the submission key", channelType)
	}
}

func TestInitTaskKeepsOnlyTheAccountOfAPluginCredential(t *testing.T) {
	line, err := jsplugin.Credential{Plugin: "cred-plugin", AccountID: "acct-1"}.Line()
	require.NoError(t, err)
	relayInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType: constant.ChannelTypeTaskPlugin,
		ApiKey:      line,
	}}

	task := InitTask(constant.TaskPlatform("kling"), relayInfo)

	assert.Empty(t, task.PrivateData.Key, "the channel replaces an expired credential line, so polling must not keep the submitted one")
	assert.Equal(t, "acct-1", task.PrivateData.CredentialAccount)
}
