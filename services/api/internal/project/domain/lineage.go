package domain

import (
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// Lineage (spec section 12). A link is one approved fact: a project came from, or merged into, another.
// The ancestor is the source, the predecessor or the parent; the descendant is the child or the survivor.
// Links are append-only and never deleted, so the predecessor's identity and history stay visible.

// Relation names the kind of a lineage link, as the spec names them.
type Relation string

const (
	RelSplitFrom   Relation = "SPLIT_FROM"    // child SPLIT_FROM source
	RelMergedInto  Relation = "MERGED_INTO"   // predecessor MERGED_INTO survivor
	RelSpunOffFrom Relation = "SPUN_OFF_FROM" // spun-off child SPUN_OFF_FROM parent
)

// EvLineageRecorded is journaled on every project a lineage change involves.
const EvLineageRecorded = "lineage_recorded"

// Link is one lineage edge.
type Link struct {
	Relation     Relation  `json:"relation"`
	AncestorID   kernel.ID `json:"ancestor_id"`
	DescendantID kernel.ID `json:"descendant_id"`
	ApprovalID   kernel.ID `json:"approval_id"`
	RecordedAt   time.Time `json:"recorded_at"`
}

// Involves reports whether the link touches project id.
func (l Link) Involves(id kernel.ID) bool { return l.AncestorID == id || l.DescendantID == id }
