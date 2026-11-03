package service

import (
	"net/http"

	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
)

// The response model rewrite lives here so http.go stays identical to
// upstream except for the single call from IOCopyBytesGracefully.

// rewriteLocalResponseModel rewrites protocol-level model fields in the
// response body to the user-visible model name. On failure it logs the error,
// aborts the response with 500, and returns false so the caller stops writing.
func rewriteLocalResponseModel(c *gin.Context, data []byte) ([]byte, bool) {
	rewritten, err := relaycommon.RewriteResponseModel(data, relaycommon.GetUserResponseModelOverride(c))
	if err != nil {
		logger.LogError(c, err.Error())
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to rewrite response model"})
		return nil, false
	}
	return rewritten, true
}
