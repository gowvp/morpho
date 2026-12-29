package studio

import "time"

type Operation string

const (
	TextToVideo      Operation = "text_to_video"
	ImageToVideo     Operation = "image_to_video"
	ReferenceToVideo Operation = "reference_to_video"
	ImageGenerate    Operation = "image_generate"
	ImageEdit        Operation = "image_edit"
	FaceSwap         Operation = "face_swap"
)

type State string

const (
	Queued         State = "queued"
	Submitting     State = "submitting"
	Running        State = "running"
	Downloading    State = "downloading"
	Succeeded      State = "succeeded"
	Failed         State = "failed"
	Unknown        State = "unknown_submission"
	DownloadFailed State = "download_failed"
	Paused         State = "paused"
	Cancelled      State = "cancelled"
)

type Asset struct {
	ID         string    `json:"id" gorm:"primaryKey;size:36"`
	Name       string    `json:"name"`
	MIME       string    `json:"mime"`
	Bytes      int64     `json:"bytes"`
	SHA256     string    `json:"sha256"`
	StorageKey string    `json:"-" gorm:"uniqueIndex"`
	Generated  bool      `json:"generated"`
	Mock       bool      `json:"mock"`
	JobID      string    `json:"jobId,omitempty" gorm:"index"`
	CreatedAt  time.Time `json:"createdAt"`
}
type Provider struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	BaseURL   string    `json:"baseUrl"`
	Model     string    `json:"model"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type ProviderView struct {
	Provider
	Operations         []Operation `json:"operations"`
	CredentialReady    bool        `json:"credentialReady"`
	RequiresCredential bool        `json:"requiresCredential"`
}
type MediaRef struct {
	AssetID string `json:"assetId,omitempty"`
	URL     string `json:"url,omitempty"`
	Role    string `json:"role"`
}
type Request struct {
	Operation  Operation  `json:"operation"`
	Prompt     string     `json:"prompt"`
	Media      []MediaRef `json:"media"`
	Duration   int        `json:"duration,omitempty"`
	Ratio      string     `json:"ratio,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
}
type Job struct {
	ID            string    `json:"id" gorm:"primaryKey;size:36"`
	ProviderID    string    `json:"providerId" gorm:"index"`
	ProviderName  string    `json:"providerName"`
	ProviderKind  string    `json:"providerKind"`
	BaseURL       string    `json:"-" `
	Model         string    `json:"model"`
	Request       Request   `json:"request" gorm:"serializer:json;type:text"`
	State         State     `json:"state" gorm:"index"`
	ExternalID    string    `json:"externalId,omitempty"`
	ResultURL     string    `json:"-"`
	ResultAssetID string    `json:"resultAssetId,omitempty"`
	Error         string    `json:"error,omitempty"`
	Progress      int       `json:"progress"`
	Mock          bool      `json:"mock"`
	RetryOf       string    `json:"retryOf,omitempty"`
	Revision      uint64    `json:"revision"`
	NextCheckAt   time.Time `json:"-" gorm:"index"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
type ProviderInput struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	Enabled bool   `json:"enabled"`
	APIKey  string `json:"apiKey"`
	SaveKey bool   `json:"saveKey"`
}
type CreateJobInput struct {
	ProviderID      string  `json:"providerId"`
	Request         Request `json:"request"`
	ConfirmCharge   bool    `json:"confirmCharge"`
	AuthorizedMedia bool    `json:"authorizedMedia"`
	AuthorizedFaces bool    `json:"authorizedFaces"`
}
