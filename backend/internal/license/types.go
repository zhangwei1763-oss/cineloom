package license

// Payload matches the Ed25519-signed assertion issued by cineloom-license-server.
type Payload struct {
	Code         string `json:"code"`
	Plan         string `json:"plan"`
	DurationDays int    `json:"duration_days"`
	MachineID    string `json:"machine_id"`
	IssuedAt     int64  `json:"issued_at"`
	ExpiresAt    int64  `json:"expires_at"`
	RefreshAfter int64  `json:"refresh_after"`
	GraceUntil   int64  `json:"grace_until"`
	ServerTime   int64  `json:"server_time"`
}

// Status is returned by GET /api/license/status to the desktop frontend.
type Status struct {
	Required      bool   `json:"required"`
	Licensed      bool   `json:"licensed"`
	Code          string `json:"code,omitempty"`
	Plan          string `json:"plan,omitempty"`
	DurationDays  int    `json:"durationDays,omitempty"`
	ExpiresAt     int64  `json:"expiresAt,omitempty"`
	RemainingDays int    `json:"remainingDays,omitempty"`
	MachineID     string `json:"machineId,omitempty"`
	WeChat        string `json:"wechat,omitempty"`
	PurchaseURL   string `json:"purchaseUrl,omitempty"`
	OfflineGrace  bool   `json:"offlineGrace,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Message       string `json:"message,omitempty"`
}
