package contract

import (
	"encoding/json"
	"time"
)

// AcceptedEvidence is copied once. No source-harness read is needed to use it.
type AcceptedEvidence struct {
	Session           *SessionRef `json:"session"`
	TaskID            int64       `json:"taskId"`
	Title             string      `json:"title"`
	TreeID            *int64      `json:"treeId"`
	TreeTitle         *string     `json:"treeTitle"`
	ProjectID         int64       `json:"projectId"`
	ExternalSessionID *string     `json:"externalSessionId"`
	SessionLink       *string     `json:"sessionLink"`
	Branch            *string     `json:"branch"`
	// ReportedBranch: the branch an agent or a person recorded (ADR 0039;
	// omitted when none). Branch falls back to the harness's checkout.
	ReportedBranch   *string    `json:"reportedBranch,omitempty"`
	WorktreePath     *string    `json:"worktreePath"`
	ExecutionState   TaskState  `json:"executionState"`
	RunID            *string    `json:"runId"`
	ReplyRunID       *string    `json:"replyRunId"`
	ReplyItemID      *string    `json:"replyItemId"`
	Reply            *string    `json:"reply"`
	ReplyTruncated   bool       `json:"replyTruncated"`
	ReplyAt          *time.Time `json:"replyAt"`
	ObservedAt       *time.Time `json:"observedAt"`
	JournalThroughID int64      `json:"journalThroughId"`
	// PRURL: the pull request a report named (ADR 0016; omitted when none).
	PRURL *string `json:"prUrl,omitempty"`
	// ReportedBy: "agent" or "you" when the reply is a report's summary
	// rather than an observed final reply (omitted otherwise).
	ReportedBy *string `json:"reportedBy,omitempty"`
	// Commit, Links and Reporter: what a report named (ADR 0016
	// "Reporters, sessions and evidence"; omitted when none). Unverified.
	Commit   *string      `json:"commit,omitempty"`
	Links    []ReportLink `json:"links,omitempty"`
	Reporter *Reporter    `json:"reporter,omitempty"`
}

// ReportLink is a labelled link a report named (a CI run, a deploy, a doc).
type ReportLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// UnmarshalJSON reads accepted evidence captured before API v9.
func (e *AcceptedEvidence) UnmarshalJSON(b []byte) error {
	type evidence AcceptedEvidence
	var v struct {
		evidence
		ExternalSessionID json.RawMessage `json:"externalSessionId"`
		SessionLink       json.RawMessage `json:"sessionLink"`
		ThreadID          json.RawMessage `json:"threadId"`
		ThreadLink        json.RawMessage `json:"threadLink"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v.ExternalSessionID == nil {
		v.ExternalSessionID = v.ThreadID
	}
	if v.ExternalSessionID != nil {
		if err := json.Unmarshal(v.ExternalSessionID, &v.evidence.ExternalSessionID); err != nil {
			return err
		}
	}
	if v.SessionLink == nil {
		v.SessionLink = v.ThreadLink
	}
	if v.SessionLink != nil {
		if err := json.Unmarshal(v.SessionLink, &v.evidence.SessionLink); err != nil {
			return err
		}
	}
	if v.ExecutionState == "settled" {
		v.ExecutionState = StateDone
	}
	*e = AcceptedEvidence(v.evidence)
	return nil
}

type Acceptance struct {
	Attribution
	ID         int64            `json:"id"`
	TaskID     int64            `json:"taskId"`
	AcceptedAt time.Time        `json:"acceptedAt"`
	CapturedAt time.Time        `json:"capturedAt"`
	Provenance string           `json:"provenance"`
	Evidence   AcceptedEvidence `json:"evidence"`
	Note       string           `json:"note"`
	// Published is the publication this acceptance pinned (#901; nil: none,
	// including every acceptance before Teams). Never serialized raw: the
	// API projects it (db.SharedResult).
	Published *Publication `json:"-"`
}

type AcceptanceResult struct {
	Revision     int64  `json:"revision"`
	AcceptanceID *int64 `json:"acceptanceId"`
	// Replayed: an exact requestId replay returned the original result
	// without applying it again (not part of the response).
	Replayed bool `json:"-"`
}

// Publication is one structured result Stage published for a task (#901,
// docs/storage.md "Published results"): only shareable metadata, already
// sanitized by the publisher. Revision orders a task's publications;
// Version is the sanitizing rule set that produced it. Absent fields stay
// nil or empty.
type Publication struct {
	ID        int64        `json:"id"`
	TaskID    int64        `json:"taskId"`
	Attempt   *int         `json:"attempt"`
	Revision  int64        `json:"revision"`
	Version   int          `json:"version"`
	Source    string       `json:"source"`
	Summary   *string      `json:"summary"`
	Links     []ReportLink `json:"links"`
	PRURL     *string      `json:"prUrl"`
	Commit    *string      `json:"commit"`
	CreatedAt time.Time    `json:"createdAt"`
}

type AcceptanceRequest struct {
	RequestID string `json:"requestId"`
	// Revision is the acceptance revision the caller saw. Complete requires
	// it; reopen without it (0) acts on the current revision.
	Revision        int64  `json:"revision"`
	EvidenceVersion string `json:"evidenceVersion"`
	Note            string `json:"note"`
	// CallerSession is the agent session that reopens (attribution only; not
	// part of the request body or its requestId replay check).
	CallerSession *SessionRef `json:"-"`
}

// PublishedResult is the one result projection every audience of a task
// reads (#901; #902, #903 and #908 consume it): what the work produced,
// never live session content. Absent fields are omitted, never invented.
// Source is report or observation for a publication, snapshot for an
// accepted result captured before publications (its verified report
// fields only).
type PublishedResult struct {
	Summary     *string      `json:"summary,omitempty"`
	Links       []ReportLink `json:"links,omitempty"`
	PRURL       *string      `json:"prUrl,omitempty"`
	Commit      *string      `json:"commit,omitempty"`
	Source      string       `json:"source"`
	PublishedAt time.Time    `json:"publishedAt"`
}
