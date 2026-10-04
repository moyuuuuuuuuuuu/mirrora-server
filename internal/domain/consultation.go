package domain

import "time"

type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

type Consultation struct {
	ID             string    `json:"id"`
	UserID         int64     `json:"-"`
	Module         string    `json:"module"`
	PhotoURL       string    `json:"photo_url"`
	GarmentURL     string    `json:"garment_url,omitempty"`
	Presentation   string    `json:"presentation"`
	Preferences    string    `json:"preferences"`
	IncludeBeauty  bool      `json:"include_beauty"`
	Status         Status    `json:"status"`
	Analysis       string    `json:"analysis,omitempty"`
	ResultImageURL string    `json:"result_image_url,omitempty"`
	ErrorCode      string    `json:"error_code,omitempty"`
	ErrorDetail    string    `json:"error_detail,omitempty"`
	WorkflowTrace  string    `json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
