package perchline

import "time"

// Line is an organizational grouping of operators and child Lines. It is
// deliberately metadata-only at this stage: Lines do not spawn runs or agents.
// Output is a human-readable contract description, not an artifact schema.
type Line struct {
	ID             string     `yaml:"id" json:"id"`
	Name           string     `yaml:"name,omitempty" json:"name"`
	Description    string     `yaml:"description,omitempty" json:"description"`
	Output         string     `yaml:"output,omitempty" json:"output,omitempty"`
	LeadOperatorID string     `yaml:"lead_operator_id,omitempty" json:"lead_operator_id,omitempty"`
	ParentLineID   *string    `yaml:"parent_line_id,omitempty" json:"parent_line_id"`
	CreatedAt      time.Time  `yaml:"-" json:"created_at"`
	UpdatedAt      time.Time  `yaml:"-" json:"updated_at"`
	DeletedAt      *time.Time `yaml:"-" json:"deleted_at,omitempty"`
}

// Deleted reports whether the Line has been soft-deleted.
func (l *Line) Deleted() bool { return l != nil && l.DeletedAt != nil }
