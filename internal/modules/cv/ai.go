package cv

import (
	"rextra-backend/internal/entity"
	"rextra-backend/internal/pkg/gcloud"

	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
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

type AIScoreItem struct {
	ID           string   `json:"id"`
	Section      string   `json:"section"`
	Title        string   `json:"title"`
	Name         string   `json:"name"`
	Organization string   `json:"organization"`
	Original     string   `json:"original"`
	Bullets      []string `json:"bullets"`
}

// AIScoreRequest carries no contact data, links, institution or GPA (spec 8.3).
type AIScoreRequest struct {
	Language       string        `json:"language"`
	TargetPosition string        `json:"target_position"`
	Education      []AIEducation `json:"education"`
	Summary        string        `json:"summary"`
	Items          []AIScoreItem `json:"items"`
}

type AIFinding struct {
	ID         string `json:"id"`
	Before     string `json:"before"`
	Issue      string `json:"issue"`
	Suggestion string `json:"suggestion"`
}

type AIScoreResponse struct {
	Findings []AIFinding `json:"findings"`
}

// AIActivityReviewRequest carries no organization, location or proof link.
type AIActivityReviewRequest struct {
	Name       string `json:"name"`
	Category   string `json:"category"`
	Role       string `json:"role"`
	Ongoing    bool   `json:"ongoing"`
	Activities string `json:"activities"`
	Outcomes   string `json:"outcomes"`
}

// Scorer reviews the writing of a CV or of one Portofolio activity.
type Scorer interface {
	Score(ctx context.Context, req AIScoreRequest) (AIScoreResponse, error)
	ReviewActivity(ctx context.Context, req AIActivityReviewRequest) (AIScoreResponse, error)
}

// AIJobRequest is a pasted job ad without the recruiter's contact details.
type AIJobRequest struct {
	Text string `json:"text"`
}

// AIJobResponse has no positions when the text is not a job ad.
type AIJobResponse struct {
	Company   string                `json:"company"`
	Language  string                `json:"language"`
	Positions entity.CVJobPositions `json:"positions"`
}

// JobReader lists the requirements of a job ad.
type JobReader interface {
	ReadJob(ctx context.Context, req AIJobRequest) (AIJobResponse, error)
}

// AITailorRequirement is something the job asks for that the user's own data
// shows. Missing requirements are never sent.
type AITailorRequirement struct {
	Label   string   `json:"label"`
	Terms   []string `json:"terms"`
	ItemIDs []string `json:"item_ids"`
}

// AITailorRequest carries no contact data, links, institution, GPA or ad text.
type AITailorRequest struct {
	Language       string                `json:"language"`
	TargetPosition string                `json:"target_position"`
	Education      []AIEducation         `json:"education"`
	Summary        string                `json:"summary"`
	Skills         []string              `json:"skills"`
	Items          []AIScoreItem         `json:"items"`
	Requirements   []AITailorRequirement `json:"requirements"`
}

// AITailoredBullet replaces the bullet at Index, or is new when Index is nil.
type AITailoredBullet struct {
	ID    string `json:"id"`
	Index *int   `json:"index"`
	Text  string `json:"text"`
}

type AITailorResponse struct {
	Summary  string             `json:"summary"` // empty: keep the old one
	Relevant []string           `json:"relevant"`
	Bullets  []AITailoredBullet `json:"bullets"`
	Rejected int                `json:"rejected"`
}

// Tailor adapts an edited CV to one job.
type Tailor interface {
	Tailor(ctx context.Context, req AITailorRequest) (AITailorResponse, error)
}

// Drafter writes the AI part of a draft.
type Drafter interface {
	Draft(ctx context.Context, req AIDraftRequest) (AIDraftResponse, error)
}

type httpDrafter struct {
	baseURL, key string
	client       *http.Client
}

// NewHTTPDrafter calls REXTRA-AI's /api/v1/cv routes with the shared
// internal key; nothing from the user's request headers is forwarded.
func NewHTTPDrafter(baseURL, key string) Drafter {
	return &httpDrafter{baseURL: strings.TrimRight(baseURL, "/"), key: key, client: gcloud.Client(strings.TrimRight(baseURL, "/"), os.Getenv("AI_BACKEND_AUTH") == "google", AITimeout)}
}

func (d *httpDrafter) Draft(ctx context.Context, req AIDraftRequest) (AIDraftResponse, error) {
	var out AIDraftResponse
	err := d.post(ctx, "draft", req, &out)
	return out, err
}

func (d *httpDrafter) Score(ctx context.Context, req AIScoreRequest) (AIScoreResponse, error) {
	var out AIScoreResponse
	err := d.post(ctx, "score", req, &out)
	return out, err
}

func (d *httpDrafter) ReviewActivity(ctx context.Context, req AIActivityReviewRequest) (AIScoreResponse, error) {
	var out AIScoreResponse
	err := d.post(ctx, "activity", req, &out)
	return out, err
}

func (d *httpDrafter) ReadJob(ctx context.Context, req AIJobRequest) (AIJobResponse, error) {
	var out AIJobResponse
	err := d.post(ctx, "job", req, &out)
	return out, err
}

func (d *httpDrafter) Tailor(ctx context.Context, req AITailorRequest) (AITailorResponse, error) {
	var out AITailorResponse
	err := d.post(ctx, "tailor", req, &out)
	return out, err
}

func (d *httpDrafter) post(ctx context.Context, action string, req, out any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL+"/api/v1/cv/"+action, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Internal-Key", d.key)
	resp, err := d.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("cv %s: AI answered %d", action, resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}
