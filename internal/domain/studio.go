package domain

import "time"

type PersonBase struct {
	ID          string    `json:"id"`
	OriginalURL string    `json:"original_url"`
	BaseURL     string    `json:"base_url"`
	DisplayURL  string    `json:"display_url"`
	MaskURL     string    `json:"mask_url"`
	Confirmed   bool      `json:"confirmed"`
	Preparation string    `json:"preparation"`
	BodyStatus  string    `json:"body_status,omitempty"`
	Rotation    float64   `json:"rotation"`
	Perspective float64   `json:"perspective"`
	AutoCorrect bool      `json:"auto_correct"`
	CreatedAt   time.Time `json:"created_at"`
}

type LookItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Prompt   string `json:"prompt"`
	AssetURL string `json:"asset_url,omitempty"`
}
type LookSlot struct {
	Items       []LookItem `json:"items"`
	Tone        string     `json:"tone"`
	Refinements []string   `json:"refinements"`
}
type LookState struct {
	Version int                 `json:"version"`
	Slots   map[string]LookSlot `json:"slots"`
}
type StudioContext struct {
	BaseID     string       `json:"base_id"`
	Look       LookState    `json:"look"`
	EditRegion [][2]float64 `json:"edit_region,omitempty"`
	EditScope  string       `json:"edit_scope,omitempty"`
}
