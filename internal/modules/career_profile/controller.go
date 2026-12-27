package careerprofile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

const (
	msgNotConfigured     = "Layanan Kenali Diri belum dikonfigurasi."
	msgUnreachable       = "Layanan Kenali Diri sedang tidak bisa dihubungi. Coba lagi sebentar."
	msgPersonaRequired   = "Selesaikan tes persona dulu untuk membuka Kenali Diri."
	msgEducationRequired = "Simpan data pendidikanmu di Jejak Studi dulu."
	educationMission     = "education_saved"
	maxRequestBody       = 1 << 20
)

// PersonaReader is the part of persona.PersonaService the start gate needs.
type PersonaReader interface {
	Get(ctx context.Context, userID string) (*dto_response.GetPersonaResponse, error)
}

type Controller struct {
	ai       AIClient // nil when AI_BACKEND_URL is not set
	personas PersonaReader
}

func NewController(ai AIClient, personas PersonaReader) *Controller {
	return &Controller{ai: ai, personas: personas}
}

// Forward proxies the request to aiPath with its body unchanged.
func (c *Controller) Forward(aiPath func(*gin.Context) string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		body, ok := readBody(ctx)
		if !ok {
			return
		}
		c.send(ctx, aiPath(ctx), body)
	}
}

// Start checks the persona gate, then forwards with persona_type taken from
// the database (upper-cased, as the AI expects), whatever the client sent.
func (c *Controller) Start(aiPath string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if c.ai == nil {
			ctx.JSON(http.StatusServiceUnavailable, failure(msgNotConfigured, "", "E5030"))
			return
		}
		userID, err := utils.GetUserIdFromCtx(ctx)
		if err != nil {
			ctx.JSON(http.StatusUnauthorized, failure("Silakan login ulang.", "", "E4011"))
			return
		}
		persona, err := c.personas.Get(ctx.Request.Context(), userID)
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, failure("Gagal membaca persona.", "", "E5001"))
			return
		}
		if persona == nil || persona.PersonaType == "" {
			ctx.JSON(http.StatusForbidden, failure(msgPersonaRequired, "persona_required", "E4030"))
			return
		}
		if !missionDone(persona, educationMission) {
			ctx.JSON(http.StatusForbidden, failure(msgEducationRequired, "education_required", "E4030"))
			return
		}

		raw, ok := readBody(ctx)
		if !ok {
			return
		}
		payload := map[string]any{}
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &payload); err != nil {
				ctx.JSON(http.StatusBadRequest, failure("Format permintaan tidak valid.", "", "E4000"))
				return
			}
		}
		payload["persona_type"] = strings.ToUpper(persona.PersonaType)
		body, _ := json.Marshal(payload)
		c.send(ctx, aiPath, body)
	}
}

func (c *Controller) send(ctx *gin.Context, aiPath string, body []byte) {
	if c.ai == nil {
		ctx.JSON(http.StatusServiceUnavailable, failure(msgNotConfigured, "", "E5030"))
		return
	}
	status, resp, err := c.ai.Do(ctx.Request.Context(), ctx.Request.Method, aiPath, body,
		ctx.GetHeader("Authorization"), ctx.Request.URL.Query())
	if err != nil {
		ctx.JSON(http.StatusBadGateway, failure(msgUnreachable, "", "E5020"))
		return
	}
	if status >= 200 && status < 300 {
		ctx.Data(status, "application/json", resp)
		return
	}
	ctx.JSON(status, NormalizeAIError(status, resp))
}

func readBody(ctx *gin.Context) ([]byte, bool) {
	if ctx.Request.Body == nil {
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxRequestBody))
	if err != nil {
		ctx.JSON(http.StatusRequestEntityTooLarge, failure("Permintaan terlalu besar.", "", "E4130"))
		return nil, false
	}
	return body, true
}

func missionDone(p *dto_response.GetPersonaResponse, key string) bool {
	for _, m := range p.Missions {
		if m.Key == key {
			return m.IsCompleted
		}
	}
	return false
}
