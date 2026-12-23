package middleware

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

// Entry model modifier normalization lives here so distributor.go stays
// identical to upstream except for the single call from getModelFromJSONBody.

// applyLocalEntryModelModifiers expands modifier model names ("base@mods")
// into native protocol fields before channel selection, swapping the request
// body storage when it changes.
func applyLocalEntryModelModifiers(c *gin.Context, model string, storage common.BodyStorage) (string, common.BodyStorage, error) {
	var format types.RelayFormat
	if c.Request.Method == http.MethodPost {
		switch c.Request.URL.Path {
		case "/v1/chat/completions":
			format = types.RelayFormatOpenAI
		case "/v1/responses":
			format = types.RelayFormatOpenAIResponses
		case "/v1/messages":
			format = types.RelayFormatClaude
		}
	}
	if format != "" && strings.Contains(model, "@") {
		// Only modifier model names need the full request body; a disk-backed
		// body is read once through the reader, while regular requests keep
		// the upstream zero-copy streaming validation path.
		var requestBody []byte
		if storage.IsDisk() {
			reader, readErr := storage.NewReader()
			if readErr != nil {
				return model, storage, readErr
			}
			requestBody, readErr = io.ReadAll(reader)
			_ = reader.Close()
			if readErr != nil {
				return model, storage, readErr
			}
		} else {
			bodyBytes, readErr := storage.Bytes()
			if readErr != nil {
				return model, storage, readErr
			}
			requestBody = bodyBytes
		}
		patched, base, err := helper.NormalizeEntryModelModifiers(requestBody, model, format)
		if err != nil {
			return model, storage, err
		}
		if base != model {
			newStorage, err := common.CreateBodyStorage(patched)
			if err != nil {
				return model, storage, err
			}
			if err := storage.Close(); err != nil {
				common.CleanupBodyStorage(c)
				_ = newStorage.Close()
				return model, storage, fmt.Errorf("close previous request body: %w", err)
			}
			storage = newStorage
			c.Set(common.KeyBodyStorage, storage)
			c.Set(common.KeyRequestBody, nil)
			c.Request.ContentLength = int64(len(patched))
			model = base
		}
	}
	return model, storage, nil
}
