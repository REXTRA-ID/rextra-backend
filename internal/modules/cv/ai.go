package cv

import (
	"rextra-backend/internal/entity"

	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// AITimeout is how long the backend waits for a draft. REXTRA-AI gives up
// after 100 s and the app waits 150 s.
const AITimeout = 120 * time.Second

// AIEducation says whether the user still studies, so the AI does not call
// a student a graduate. Graduation is the expected or actual month.
type AIEducation struct {
	Level      string `json:"level"`
	Program    string `json:"program"`
	Ongoing    bool   `json:"ongoing"`
	Graduation string `json:"graduation"`
}

func aiEducation(list []entity.CVEducation) []AIEducation {
	out := make([]AIEducation, 0, len(list))
	for _, e := range list {
		out = append(out, AIEducation{Level: e.Level, Program: e.Program, Ongoing: e.Ongoing, Graduation: e.End})
	}
	return out
}

type AIActivity struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Organization string `json:"organization"`
	Start        string `json:"start"`
	End          string `json:"end"`
	Activities   string `json:"activities"`
	Outcomes     string `json:"outcomes"`
}

// AIDraftRequest carries no name, email, phone, city or links (spec 8.3).
type AIDraftRequest struct {
	Language       string        `json:"language"`
	TargetPosition string        `json:"target_position"`
	Education      []AIEducation `json:"education"`
	Activities     []AIActivity  `json:"activities"`
}

type AIDraftItem struct {
	ID       string   `json:"id"`
	Relevant bool     `json:"relevant"`
	Bullets  []string `json:"bullets"`
}

type AIQuestion struct {
	ID       string `json:"id"`
	Question string `json:"question"`
}

type AIDraftResponse struct {
	Summary         string        `json:"summary"`
	Items           []AIDraftItem `json:"items"`
	Questions       []AIQuestion  `json:"questions"`
	RejectedBullets int           `json:"rejected_bullets"`
}

// Drafter writes the AI part of a draft.
type Drafter interface {
	Draft(ctx context.Context, req AIDraftRequest) (AIDraftResponse, error)
}

type httpDrafter struct {
	baseURL, key string
	client       *http.Client
}

// NewHTTPDrafter calls REXTRA-AI's /api/v1/cv/draft with the shared
// internal key; nothing from the user's request headers is forwarded.
func NewHTTPDrafter(baseURL, key string) Drafter {
	return &httpDrafter{baseURL: strings.TrimRight(baseURL, "/"), key: key, client: &http.Client{Timeout: AITimeout}}
}

func (d *httpDrafter) Draft(ctx context.Context, req AIDraftRequest) (AIDraftResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return AIDraftResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL+"/api/v1/cv/draft", bytes.NewReader(body))
	if err != nil {
		return AIDraftResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Internal-Key", d.key)
	resp, err := d.client.Do(httpReq)
	if err != nil {
		return AIDraftResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return AIDraftResponse{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return AIDraftResponse{}, fmt.Errorf("cv draft: AI answered %d", resp.StatusCode)
	}
	var out AIDraftResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return AIDraftResponse{}, err
	}
	return out, nil
}
