package careerprofile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

const aiFallbackMessage = "Layanan Kenali Diri mengalami gangguan. Coba lagi sebentar."

// NormalizeAIError turns a FastAPI error body ({"detail": ...}) into the app's
// error envelope. detail may be a string, an object with error/message, or
// FastAPI's validation list of {msg}.
func NormalizeAIError(status int, body []byte) gin.H {
	out := gin.H{
		"success":    false,
		"message":    aiFallbackMessage,
		"error":      "",
		"error_code": fmt.Sprintf("AI%d", status),
		"data":       nil,
	}
	var parsed struct {
		Detail any `json:"detail"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return out
	}
	switch d := parsed.Detail.(type) {
	case string:
		if d != "" {
			out["message"] = d
		}
	case map[string]any:
		if m, ok := d["message"].(string); ok && m != "" {
			out["message"] = m
		}
		if e, ok := d["error"].(string); ok {
			out["error"] = e
		}
		out["data"] = d
	case []any:
		var msgs []string
		for _, item := range d {
			if m, ok := item.(map[string]any); ok {
				if s, ok := m["msg"].(string); ok && s != "" {
					msgs = append(msgs, s)
				}
			}
		}
		if len(msgs) > 0 {
			out["message"] = strings.Join(msgs, "; ")
		}
	}
	return out
}

func failure(message, errCode, code string) gin.H {
	return gin.H{"success": false, "message": message, "error": errCode, "error_code": code, "data": nil}
}
