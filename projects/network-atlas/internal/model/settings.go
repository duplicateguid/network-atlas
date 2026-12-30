package model

// ScheduleSettings controls the scan tiers.
type ScheduleSettings struct {
	SweepIntervalMinutes int      `json:"sweepIntervalMinutes"` // zero: only on request
	InventoryAt          string   `json:"inventoryAt"`          // local "HH:MM"; empty: only on request
	ApprovedSubnets      []string `json:"approvedSubnets"`
}

// AISend chooses what an enrichment request carries. EnrichDevice says which
// fields each switch covers. Raw captures, usernames and full MAC addresses are
// never sent: MAC addresses are always stripped from every string, including
// ones embedded in hostnames or advertised names.
type AISend struct {
	Names    bool `json:"names"`
	Services bool `json:"services"`
}

// AISettings controls enrichment.
type AISettings struct {
	Enabled    bool   `json:"enabled"`
	CLI        string `json:"cli"`
	Model      string `json:"model"`
	DailyLimit int    `json:"dailyLimit"` // see AIStatus.DailyLimit; negative is invalid
	Send       AISend `json:"send"`
}

// Settings answers GET /api/settings.
type Settings struct {
	Schedule ScheduleSettings `json:"schedule"`
	AI       AISettings       `json:"ai"`
}

// SchedulePatch changes the fields of ScheduleSettings that are set. Subnets
// are approved through POST /api/subnets.
type SchedulePatch struct {
	SweepIntervalMinutes *int    `json:"sweepIntervalMinutes,omitempty"`
	InventoryAt          *string `json:"inventoryAt,omitempty"`
}

// AIPatch changes the fields of AISettings that are set.
type AIPatch struct {
	Enabled    *bool   `json:"enabled,omitempty"`
	CLI        *string `json:"cli,omitempty"`
	Model      *string `json:"model,omitempty"`
	DailyLimit *int    `json:"dailyLimit,omitempty"`
	Send       *AISend `json:"send,omitempty"`
}

// SettingsPatch is the body of PATCH /api/settings.
type SettingsPatch struct {
	Schedule *SchedulePatch `json:"schedule,omitempty"`
	AI       *AIPatch       `json:"ai,omitempty"`
}
