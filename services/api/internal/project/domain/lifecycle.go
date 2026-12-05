package domain

// Status is a project lifecycle state (spec §5.3).
type Status string

const (
	Draft       Status = "DRAFT"
	Proposed    Status = "PROPOSED"
	UnderReview Status = "UNDER_REVIEW"
	Approved    Status = "APPROVED"
	Active      Status = "ACTIVE"
	OnHold      Status = "ON_HOLD"
	Suspended   Status = "SUSPENDED"
	Closing     Status = "CLOSING"
	Closed      Status = "CLOSED"
	Archived    Status = "ARCHIVED"
	Rejected    Status = "REJECTED"
	Cancelled   Status = "CANCELLED"
	Split       Status = "SPLIT"
	Merged      Status = "MERGED"
)

// Action is a semantic lifecycle command. Clients never patch status directly.
type Action string

const (
	ActSubmit       Action = "submit"        // DRAFT -> PROPOSED
	ActWithdraw     Action = "withdraw"      // PROPOSED -> DRAFT
	ActStartReview  Action = "start_review"  // PROPOSED -> UNDER_REVIEW
	ActReturn       Action = "return"        // UNDER_REVIEW -> DRAFT
	ActApprove      Action = "approve"       // UNDER_REVIEW -> APPROVED
	ActReject       Action = "reject"        // UNDER_REVIEW -> REJECTED
	ActActivate     Action = "activate"      // APPROVED -> ACTIVE
	ActHold         Action = "hold"          // ACTIVE -> ON_HOLD
	ActResume       Action = "resume"        // ON_HOLD -> ACTIVE
	ActSuspend      Action = "suspend"       // ACTIVE|ON_HOLD -> SUSPENDED
	ActReinstate    Action = "reinstate"     // SUSPENDED -> ACTIVE (reapproval)
	ActStartClosure Action = "start_closure" // ACTIVE|ON_HOLD|SUSPENDED -> CLOSING
	ActAbortClosure Action = "abort_closure" // CLOSING -> ACTIVE
	ActClose        Action = "close"         // CLOSING -> CLOSED
	ActReopen       Action = "reopen"        // CLOSED -> ACTIVE (approval)
	ActArchive      Action = "archive"       // CLOSED|REJECTED|CANCELLED -> ARCHIVED
	ActCancel       Action = "cancel"        // any pre-closure state -> CANCELLED
	ActMarkSplit    Action = "mark_split"    // lineage context only
	ActMarkMerged   Action = "mark_merged"   // lineage context only
	// ActFreeze is offered in allowed_actions but is not a transition: it has its own endpoint, so it is
	// deliberately absent from transitions and ParseAction still refuses it.
	ActFreeze Action = "freeze"
)

type transition struct {
	from             []Status
	to               Status
	requiresApproval bool // an approval reference must be recorded
	requiresReason   bool
}

var transitions = map[Action]transition{
	ActSubmit:       {from: []Status{Draft}, to: Proposed},
	ActWithdraw:     {from: []Status{Proposed}, to: Draft, requiresReason: true},
	ActStartReview:  {from: []Status{Proposed}, to: UnderReview},
	ActReturn:       {from: []Status{UnderReview}, to: Draft, requiresReason: true},
	ActApprove:      {from: []Status{UnderReview}, to: Approved, requiresApproval: true},
	ActReject:       {from: []Status{UnderReview}, to: Rejected, requiresReason: true},
	ActActivate:     {from: []Status{Approved}, to: Active},
	ActHold:         {from: []Status{Active}, to: OnHold, requiresReason: true},
	ActResume:       {from: []Status{OnHold}, to: Active},
	ActSuspend:      {from: []Status{Active, OnHold}, to: Suspended, requiresReason: true},
	ActReinstate:    {from: []Status{Suspended}, to: Active, requiresApproval: true, requiresReason: true},
	ActStartClosure: {from: []Status{Active, OnHold, Suspended}, to: Closing, requiresReason: true},
	ActAbortClosure: {from: []Status{Closing}, to: Active, requiresReason: true},
	ActClose:        {from: []Status{Closing}, to: Closed, requiresApproval: true, requiresReason: true},
	ActReopen:       {from: []Status{Closed}, to: Active, requiresApproval: true, requiresReason: true},
	ActArchive:      {from: []Status{Closed, Rejected, Cancelled}, to: Archived},
	ActCancel:       {from: []Status{Draft, Proposed, UnderReview, Approved, Active, OnHold, Suspended}, to: Cancelled, requiresReason: true},
	ActMarkSplit:    {from: []Status{Active, OnHold, Suspended}, to: Split, requiresApproval: true, requiresReason: true},
	ActMarkMerged:   {from: []Status{Active, OnHold, Suspended}, to: Merged, requiresApproval: true, requiresReason: true},
}

// Terminal states allow no further change except archival.
func (s Status) Terminal() bool {
	switch s {
	case Closed, Archived, Rejected, Cancelled, Split, Merged:
		return true
	}
	return false
}

// CanFreeze reports whether a governance freeze may be placed in state s: any state but a terminal one.
func (s Status) CanFreeze() bool { return !s.Terminal() }

// Editable reports whether descriptive details may change in this state.
func (s Status) Editable() bool { return !s.Terminal() && s != Closing }

// AllowedActions lists the actions valid from s (used to explain unavailable actions in the UI).
func AllowedActions(s Status) []Action {
	out := []Action{} // [] not null on the wire
	for _, a := range actionOrder {
		for _, f := range transitions[a].from {
			if f == s {
				out = append(out, a)
			}
		}
	}
	return out
}

// ParseAction validates a client-supplied action name.
func ParseAction(s string) (Action, bool) {
	_, ok := transitions[Action(s)]
	return Action(s), ok
}

var actionOrder = []Action{ActSubmit, ActWithdraw, ActStartReview, ActReturn, ActApprove, ActReject, ActActivate,
	ActHold, ActResume, ActSuspend, ActReinstate, ActStartClosure, ActAbortClosure, ActClose, ActReopen,
	ActArchive, ActCancel, ActMarkSplit, ActMarkMerged}
