package directapply

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/application/userjob"
)

// Stage is an application's position in the employer's own hiring pipeline. Every
// delivered application starts at StageNew.
type Stage string

const (
	StageNew       Stage = "new"
	StageReviewing Stage = "reviewing"
	StageInterview Stage = "interview"
	StageOffer     Stage = "offer"
	StageHired     Stage = "hired"
	StageRejected  Stage = "rejected"
)

// Stages is the pipeline vocabulary in order; migration 0270's CHECK names the same six.
var Stages = []Stage{StageNew, StageReviewing, StageInterview, StageOffer, StageHired, StageRejected}

// check refuses (ErrInvalid) a stage outside Stages.
func (st Stage) check() error {
	if !slices.Contains(Stages, st) {
		return fmt.Errorf("%w: unknown stage %q", ErrInvalid, st)
	}
	return nil
}

// candidateStage is the stage the candidate's own record shows for st. StageNew is
// "applied", what the record already reads on arrival, so a move back to it undoes a stage
// the employer set by mistake (userjob.EmployerMay lets the employer correct its own stage,
// and only its own). The candidate sees every move, and that is the point of the feature: an
// employer on freehire cannot leave an applicant guessing. A switch rather than a map, so a
// stage added to Stages fails the exhaustive lint until it maps somewhere.
func (st Stage) candidateStage() userjob.Stage {
	switch st {
	case StageNew:
		return userjob.StageApplied
	case StageReviewing:
		return userjob.StageScreening
	case StageInterview:
		return userjob.StageInterview
	case StageOffer:
		return userjob.StageOffer
	case StageHired:
		return userjob.StageAccepted
	case StageRejected:
		return userjob.StageRejected
	default:
		// check() refuses a stage outside Stages before a move reaches the mirror.
		return ""
	}
}

// Notifies reports whether moving an application to st emails the candidate. Only the
// moves a candidate acts on do; "reviewing" shows in their tracking without a letter, and a
// hire was agreed with them before the employer records it.
func (st Stage) Notifies() bool {
	return st == StageInterview || st == StageOffer || st == StageRejected
}

// maxMessage bounds the employer's note to the candidate, like the candidate's own note.
const maxMessage = 2000

// InboxApplication is one delivered application as the employer's inbox shows it.
type InboxApplication struct {
	ID             int64
	JobSlug        string
	JobTitle       string
	CandidateEmail string
	CVKind         string
	// HasCV is false for an application sent before its CV was kept; that CV reached the
	// employer by email only.
	HasCV          bool
	Note           string
	Answers        []Answer
	Stage          Stage
	StageChangedAt *time.Time
	SentAt         time.Time
	ViewedAt       *time.Time
	EmployerNotes  string
	HasUnreadReply bool
}

// InboxFilter narrows the inbox. Empty JobSlug and Stage mean every vacancy and stage.
type InboxFilter struct {
	JobSlug string
	Stage   Stage
	Search  string
	Limit   int32
	Offset  int32
}

// InboxPage is one page of the inbox, with the count of applications at every stage under
// the same vacancy narrowing. Total is how many match the whole filter.
type InboxPage struct {
	Applications []InboxApplication
	Counts       map[Stage]int64
	Total        int64
}

// StageMove is what moving an application reports back to the use case.
type StageMove struct {
	// Changed is false when the application already stood at the stage.
	Changed        bool
	CandidateID    int64
	CandidateEmail string
	JobID          int64
	JobSlug        string
	JobTitle       string
	Company        string
}

// InboxRepository is the persistence the employer's inbox needs. Every method is scoped to
// the employer's own on-site vacancies and to delivered applications, and answers
// ErrNotFound for anything else.
type InboxRepository interface {
	List(ctx context.Context, employerID int64, f InboxFilter) ([]InboxApplication, error)
	Counts(ctx context.Context, employerID int64, f InboxFilter) (map[Stage]int64, int64, error)
	UpdateWorkspace(ctx context.Context, employerID, id int64, markViewed bool, notes *string) error
	Get(ctx context.Context, employerID, id int64) (InboxApplication, error)
	// CV is the file the application sent. ErrNotFound also when no copy was kept.
	CV(ctx context.Context, employerID, id int64) (Attachment, error)
	SetStage(ctx context.Context, employerID, id int64, st Stage) (StageMove, error)
}

// StageMirror sets the candidate's own stage from the employer's move, when the
// candidate's record allows it. jobtracking.EmployerStages satisfies it.
type StageMirror interface {
	Mirror(ctx context.Context, userID, jobID int64, stage userjob.Stage) (bool, error)
}

// StatusNotifier emails the candidate that the employer moved their application.
// Implemented in internal/engage (emailnotify) and wired in internal/api/handler.
type StatusNotifier interface {
	SendStatusUpdate(ctx context.Context, m StatusMail) error
}

// StatusMail is the letter a candidate receives when the employer moves their application.
type StatusMail struct {
	To          string // the candidate
	ReplyTo     string // the employer account's confirmed work email
	CompanyName string
	JobTitle    string
	JobSlug     string
	Stage       Stage
	Message     string // the employer's own words, optional
}

// Inbox is the employer's side of on-site applications: reading the applications their
// vacancies received and moving each through their pipeline.
type Inbox struct {
	repo      InboxRepository
	employers Employers
	notifier  StatusNotifier
	moves     MoveRunner
}

// MoveScope is what one move works through: the inbox's persistence and the candidate's
// tracking, both on the move's own transaction.
type MoveScope struct {
	Repo   InboxRepository
	Mirror StageMirror
}

// MoveRunner runs fn as one move of an application: serialised against every other move
// of the same application, with all its database work on one transaction, committed when
// fn succeeds; the step fn returns runs after that commit, still serialised.
// ApplicationMoves satisfies it.
type MoveRunner interface {
	RunMove(ctx context.Context, id int64, fn func(context.Context, MoveScope) (func(context.Context), error)) error
}

// NewInbox builds an Inbox. Every dependency is required.
func NewInbox(repo InboxRepository, employers Employers, notifier StatusNotifier, moves MoveRunner) *Inbox {
	return &Inbox{repo: repo, employers: employers, notifier: notifier, moves: moves}
}

// Inbox page bounds.
const (
	DefaultInboxLimit = 50
	MaxInboxLimit     = 100
)

// List is one page of the delivered applications to employerID's vacancies, newest first.
func (in *Inbox) List(ctx context.Context, employerID int64, f InboxFilter) (InboxPage, error) {
	if _, err := in.employers.ActiveAccount(ctx, employerID); err != nil {
		return InboxPage{}, err
	}
	if f.Stage != "" {
		if err := f.Stage.check(); err != nil {
			return InboxPage{}, err
		}
	}
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultInboxLimit
	case f.Limit > MaxInboxLimit:
		f.Limit = MaxInboxLimit
	}
	f.Offset = max(f.Offset, 0)

	f.Search = strings.TrimSpace(f.Search)
	if utf8.RuneCountInString(f.Search) > 200 || strings.ContainsRune(f.Search, 0) {
		return InboxPage{}, fmt.Errorf("%w: invalid search text", ErrInvalid)
	}
	counts, total, err := in.repo.Counts(ctx, employerID, f)
	if err != nil {
		return InboxPage{}, err
	}
	apps, err := in.repo.List(ctx, employerID, f)
	if err != nil {
		return InboxPage{}, err
	}
	return InboxPage{Applications: apps, Counts: counts, Total: total}, nil
}

// UpdateWorkspace saves private, team-wide application metadata.
func (in *Inbox) UpdateWorkspace(ctx context.Context, employerID, id int64, markViewed bool, notes *string) (InboxApplication, error) {
	if _, err := in.employers.ActiveAccount(ctx, employerID); err != nil {
		return InboxApplication{}, err
	}
	if notes != nil && (utf8.RuneCountInString(*notes) > 4000 || strings.ContainsRune(*notes, 0)) {
		return InboxApplication{}, fmt.Errorf("%w: invalid notes", ErrInvalid)
	}
	if markViewed || notes != nil {
		if err := in.repo.UpdateWorkspace(ctx, employerID, id, markViewed, notes); err != nil {
			return InboxApplication{}, err
		}
	}
	return in.repo.Get(ctx, employerID, id)
}

// CV is the CV file an application sent, exactly as the employer received it.
func (in *Inbox) CV(ctx context.Context, employerID, id int64) (Attachment, error) {
	if _, err := in.employers.ActiveAccount(ctx, employerID); err != nil {
		return Attachment{}, err
	}
	return in.repo.CV(ctx, employerID, id)
}

// MoveResult is a moved application and whether the candidate was emailed about it.
type MoveResult struct {
	Application InboxApplication
	// Notified is true only when the letter went out. A stage that notifies but whose
	// letter failed is reported false, so the employer is never told the candidate knows
	// when they do not.
	Notified bool
}

// Move puts an application in the employer's pipeline at st. When that changes its stage,
// the candidate's own tracking follows (userjob.EmployerMay decides how far) and, for a
// stage that notifies, the candidate is emailed — with the employer's message when given,
// Reply-To the employer's work email. Neither follow-up can fail the move: the stage is
// the employer's record and is saved first; a mirror or mail failure is logged.
// A message is refused for a stage that does not notify, rather than silently dropped.
func (in *Inbox) Move(ctx context.Context, employerID, id int64, st Stage, message string) (MoveResult, error) {
	acc, err := in.employers.ActiveAccount(ctx, employerID)
	if err != nil {
		return MoveResult{}, err
	}
	if err := st.check(); err != nil {
		return MoveResult{}, err
	}
	message = strings.TrimSpace(message)
	if message != "" && !st.Notifies() {
		return MoveResult{}, fmt.Errorf("%w: a message to the candidate goes only with an interview, an offer or a rejection", ErrInvalid)
	}
	if utf8.RuneCountInString(message) > maxMessage {
		return MoveResult{}, fmt.Errorf("%w: the message is longer than %d characters", ErrInvalid, maxMessage)
	}

	// The whole move is one MoveRunner run: two moves of one application never interleave,
	// so an older move cannot mirror or mail after a newer one has, and the move's database
	// work shares one connection rather than queueing for more. The letter is the
	// after-commit step: it goes out only once the decision it announces is saved.
	var res MoveResult
	err = in.moves.RunMove(ctx, id, func(ctx context.Context, sc MoveScope) (func(context.Context), error) {
		mv, app, err := in.save(ctx, sc, employerID, id, st)
		if err != nil {
			return nil, err
		}
		res.Application = app
		if !mv.Changed || !st.Notifies() {
			return nil, nil
		}
		return func(ctx context.Context) {
			err := in.notifier.SendStatusUpdate(ctx, StatusMail{
				To:          mv.CandidateEmail,
				ReplyTo:     acc.WorkEmail,
				CompanyName: mv.Company,
				JobTitle:    mv.JobTitle,
				JobSlug:     mv.JobSlug,
				Stage:       st,
				Message:     message,
			})
			if err != nil {
				log.Printf("directapply: candidate not emailed about application %d: %v", id, err)
			}
			res.Notified = err == nil
		}, nil
	})
	if err != nil {
		return MoveResult{}, err
	}
	return res, nil
}

// save is the database part of a move: the stage, the candidate's tracking (best effort),
// and the application read back.
func (in *Inbox) save(ctx context.Context, sc MoveScope, employerID, id int64, st Stage) (StageMove, InboxApplication, error) {
	mv, err := sc.Repo.SetStage(ctx, employerID, id, st)
	if err != nil {
		return StageMove{}, InboxApplication{}, err
	}
	if mv.Changed {
		// A mirror failure is contained by the MoveScope (a savepoint in ApplicationMoves)
		// and logged, never failing the move.
		if _, err := sc.Mirror.Mirror(ctx, mv.CandidateID, mv.JobID, st.candidateStage()); err != nil {
			log.Printf("directapply: candidate's tracking not updated for application %d: %v", id, err)
		}
	}
	app, err := sc.Repo.Get(ctx, employerID, id)
	if err != nil {
		return StageMove{}, InboxApplication{}, err
	}
	return mv, app, nil
}
