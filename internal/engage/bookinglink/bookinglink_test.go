package bookinglink

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	aiplan "github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/application/calsync"
	"github.com/strelov1/freehire/internal/engage/availability"
	"github.com/strelov1/freehire/internal/engage/slots"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

type fakeRepo struct {
	link    *Link
	owner   int64
	writes  int
	busy    []slots.Interval
	booked  []NewBooking
	bookErr error
	sched   availability.Schedule
	// bookings the cancel path reads: by interview id for the candidate, by id under the
	// link for the recruiter. cancels records who cancelled what.
	bookings map[int64]Booking
	byIV     map[int64]int64
	cancels  []cancelled
	ownerRow Owner
}

type cancelled struct {
	userID    int64
	bookingID int64
	by        CancelledBy
}

func (f *fakeRepo) Schedule(context.Context, int64) (availability.Schedule, error) {
	return f.sched, nil
}

func (f *fakeRepo) Upsert(_ context.Context, userID, appID int64, seed, hash []byte, zone string) (Link, bool, error) {
	f.writes++
	if userID != f.owner {
		return Link{}, false, nil
	}
	if f.link == nil {
		f.link = &Link{ID: 1, UserID: userID, ApplicationID: appID, TokenSeed: seed, TokenHash: hash}
	}
	f.link.Zone = zone
	return *f.link, true, nil
}

func (f *fakeRepo) ForApplication(context.Context, int64, int64) (Link, bool, error) {
	if f.link == nil {
		return Link{}, false, nil
	}
	return *f.link, true, nil
}

func (f *fakeRepo) ByHash(_ context.Context, h []byte) (Link, bool, error) {
	if f.link == nil || !bytes.Equal(f.link.TokenHash, h) {
		return Link{}, false, nil
	}
	return *f.link, true, nil
}

func (f *fakeRepo) ByID(_ context.Context, id int64) (Link, bool, error) {
	if f.link == nil || f.link.ID != id {
		return Link{}, false, nil
	}
	return *f.link, true, nil
}

func (f *fakeRepo) SetHash(_ context.Context, _ int64, h []byte) error {
	f.link.TokenHash = h
	return nil
}

func (f *fakeRepo) Busy(context.Context, int64, time.Time, time.Time) ([]slots.Interval, error) {
	return f.busy, nil
}

func (f *fakeRepo) Book(_ context.Context, b NewBooking) error {
	if f.bookErr != nil {
		return f.bookErr
	}
	f.booked = append(f.booked, b)
	return nil
}

func (f *fakeRepo) Booking(_ context.Context, linkID, bookingID int64) (Booking, bool, error) {
	b, ok := f.bookings[bookingID]
	if !ok || b.LinkID != linkID {
		return Booking{}, false, nil
	}
	return b, true, nil
}

func (f *fakeRepo) BookingByInterview(_ context.Context, userID, interviewID int64) (int64, bool, error) {
	id, ok := f.byIV[interviewID]
	if !ok {
		return 0, false, nil
	}
	return id, true, nil
}

func (f *fakeRepo) Owner(context.Context, int64) (Owner, error) { return f.ownerRow, nil }

// Cancel answers like the UPDATE's guards: only a confirmed, future booking of the caller's.
func (f *fakeRepo) Cancel(_ context.Context, userID, bookingID int64, by CancelledBy) (Cancelled, bool, error) {
	f.cancels = append(f.cancels, cancelled{userID: userID, bookingID: bookingID, by: by})
	b, ok := f.bookings[bookingID]
	if !ok || b.UserID != userID || b.Status != "confirmed" || !b.StartsAt.After(now) {
		return Cancelled{}, false, nil
	}
	b.Status = "cancelled"
	f.bookings[bookingID] = b
	return b, true, nil
}

type fakePlans map[int64]bool

func (p fakePlans) RequirePaid(_ context.Context, userID int64) (aiplan.Tier, error) {
	if !p[userID] {
		return "", aiplan.ErrPaymentRequired
	}
	return "", nil
}

const owner = 7

// monday is 2026-11-16, a Monday; now sits early on it so Wednesday is well past the notice.
var now = time.Date(2026, 11, 16, 6, 0, 0, 0, time.UTC)

func newTestService(repo *fakeRepo, paid bool) *Service {
	s := New(repo, fakePlans{owner: paid}, []byte("test-key"), nil)
	s.now = func() time.Time { return now }
	return s
}

func enabled(t *testing.T) (*Service, *fakeRepo, string) {
	t.Helper()
	repo := &fakeRepo{owner: owner}
	s := newTestService(repo, true)
	tok, err := s.Enable(context.Background(), owner, 42, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return s, repo, tok
}

func TestEnableReturnsTheSameTokenAgainAndStoresOnlyItsHash(t *testing.T) {
	s, repo, tok := enabled(t)
	if len(tok) < 22 { // 128 bits in unpadded base64url
		t.Fatalf("token %q is too short", tok)
	}
	again, err := s.Enable(context.Background(), owner, 42, "Europe/Berlin")
	if err != nil || again != tok {
		t.Fatalf("second Enable = %q, %v; want %q", again, err, tok)
	}
	if read, ok, err := s.TokenFor(context.Background(), owner, 42); err != nil || !ok || read != tok {
		t.Fatalf("TokenFor = %q, %v, %v; want %q", read, ok, err, tok)
	}
	if bytes.Contains(repo.link.TokenSeed, []byte(tok)) || !bytes.Equal(repo.link.TokenHash, hashOf(tok)) {
		t.Fatal("the stored row must hold the token's hash, not the token")
	}
}

func TestEnableRefusesAFreeAccountWithoutWriting(t *testing.T) {
	repo := &fakeRepo{owner: owner}
	_, err := newTestService(repo, false).Enable(context.Background(), owner, 42, "Europe/Berlin")
	if !errors.Is(err, aiplan.ErrPaymentRequired) || repo.writes != 0 {
		t.Fatalf("err = %v, writes = %d; want ErrPaymentRequired and no write", err, repo.writes)
	}
}

func TestEnableOnSomeoneElsesApplicationIsNotFound(t *testing.T) {
	repo := &fakeRepo{owner: 99}
	_, err := newTestService(repo, true).Enable(context.Background(), owner, 42, "Europe/Berlin")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestEnableRefusesANonPlaceZone(t *testing.T) {
	for _, z := range []string{"", "Local", "EST", "Mars/Olympus"} {
		_, err := newTestService(&fakeRepo{owner: owner}, true).Enable(context.Background(), owner, 42, z)
		if !errors.Is(err, ErrInvalidZone) {
			t.Errorf("zone %q: err = %v, want ErrInvalidZone", z, err)
		}
	}
}

func TestSlotsAreWeekdayWorkingHoursInTheOwnersZone(t *testing.T) {
	s, _, tok := enabled(t)
	res, err := s.Slots(context.Background(), tok, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	if res.Zone != "Europe/Berlin" || len(res.Slots) == 0 {
		t.Fatalf("zone %q, %d slots", res.Zone, len(res.Slots))
	}
	perDay := map[string]int{}
	for _, iv := range res.Slots {
		if iv.End.Sub(iv.Start) != SlotDuration {
			t.Fatalf("slot %v is not 30 minutes", iv)
		}
		if wd := iv.Start.Weekday(); wd == time.Saturday || wd == time.Sunday {
			t.Fatalf("weekend slot %v", iv.Start)
		}
		if h := iv.Start.Hour(); h < 10 || iv.End.Hour()*60+iv.End.Minute() > 18*60 {
			t.Fatalf("slot %v outside 10:00-18:00 Berlin", iv)
		}
		perDay[iv.Start.Format(time.DateOnly)]++
	}
	if perDay["2026-11-18"] != 16 {
		t.Fatalf("Wednesday has %d slots, want 16", perDay["2026-11-18"])
	}
}

func TestAnUnknownViewerZoneFallsBackToUTC(t *testing.T) {
	s, _, tok := enabled(t)
	res, err := s.Slots(context.Background(), tok, "Nowhere/Land")
	if err != nil || res.Zone != "UTC" {
		t.Fatalf("zone %q, err %v; want UTC", res.Zone, err)
	}
}

func TestABadTokenAndALapsedOwnerAnswerAlike(t *testing.T) {
	s, repo, tok := enabled(t)
	if _, err := s.Slots(context.Background(), "nope", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad token: %v", err)
	}
	lapsed := newTestService(repo, false)
	if _, err := lapsed.Slots(context.Background(), tok, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lapsed owner slots: %v", err)
	}
	wed10 := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC) // 10:00 Berlin
	if _, err := lapsed.Book(context.Background(), BookInput{Token: tok, StartsAt: wed10, Name: "R", Email: "r@acme.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lapsed owner book: %v", err)
	}
}

func TestBookTakesAnOfferedSlotAndRefusesOffGridOrBusy(t *testing.T) {
	s, repo, tok := enabled(t)
	wed10 := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC) // 10:00 Berlin
	b, err := s.Book(context.Background(), BookInput{Token: tok, StartsAt: wed10, Name: " Jane ", Email: "jane@acme.com"})
	if err != nil {
		t.Fatal(err)
	}
	if !b.EndsAt.Equal(wed10.Add(SlotDuration)) || b.RecruiterName != "Jane" || len(repo.booked) != 1 {
		t.Fatalf("booking %+v", b)
	}

	offGrid := wed10.Add(7 * time.Minute)
	if _, err := s.Book(context.Background(), BookInput{Token: tok, StartsAt: offGrid, Name: "J", Email: "j@acme.com"}); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("10:07: %v", err)
	}
	repo.busy = []slots.Interval{{Start: wed10, End: wed10.Add(SlotDuration)}}
	if _, err := s.Book(context.Background(), BookInput{Token: tok, StartsAt: wed10, Name: "J", Email: "j@acme.com"}); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("busy slot: %v", err)
	}
}

func TestBookRefusesBadInputBeforeReadingTheLink(t *testing.T) {
	s, _, tok := enabled(t)
	at := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	for _, in := range []BookInput{
		{Token: tok, StartsAt: at, Name: "  ", Email: "j@acme.com"},
		{Token: tok, StartsAt: at, Name: "J", Email: "not-an-email"},
		{Token: tok, StartsAt: at, Name: "J", Email: "Jane <j@acme.com>"},
		{Token: tok, StartsAt: at, Name: "J\r\nBcc: x", Email: "j@acme.com"},
		{Token: tok, StartsAt: at, Name: "J\x00", Email: "j@acme.com"},
		{Token: tok, StartsAt: at, Name: "J", Email: "j\x00@acme.com"},
	} {
		if _, err := s.Book(context.Background(), in); !errors.Is(err, ErrInvalidBooking) {
			t.Errorf("%+v: err = %v, want ErrInvalidBooking", in, err)
		}
	}
}

func TestTokenForHealsAHashAfterTheKeyChanged(t *testing.T) {
	_, repo, old := enabled(t)
	s := New(repo, fakePlans{owner: true}, []byte("rotated-key"), nil)
	tok, ok, err := s.TokenFor(context.Background(), owner, 42)
	if err != nil || !ok || tok == old {
		t.Fatalf("TokenFor = %q, %v, %v", tok, ok, err)
	}
	if _, err := s.live(context.Background(), tok); err != nil {
		t.Fatalf("the healed token must resolve: %v", err)
	}
}

// Saved settings: 60-minute meetings, 48 h notice. now is Monday 06:00 UTC, so the first
// bookable Berlin hour is Wednesday 10:00 (09:00 UTC is >= now+48h only from 06:00 on).
func TestSavedDurationAndNoticeShapeSlotsAndTheBooking(t *testing.T) {
	s, repo, tok := enabled(t)
	repo.sched = availability.Schedule{
		Rules:    defaultRules,
		Zone:     "Europe/Berlin",
		Settings: &availability.Settings{Duration: time.Hour, Notice: 48 * time.Hour},
	}
	res, err := s.Slots(context.Background(), tok, "UTC")
	if err != nil || len(res.Slots) == 0 {
		t.Fatalf("slots %d, err %v", len(res.Slots), err)
	}
	for _, iv := range res.Slots {
		if iv.End.Sub(iv.Start) != time.Hour || iv.Start.Before(now.Add(48*time.Hour)) {
			t.Fatalf("slot %v breaks 60 min / 48 h", iv)
		}
	}
	at := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	b, err := s.Book(context.Background(), BookInput{Token: tok, StartsAt: at, Name: "J", Email: "j@acme.com"})
	if err != nil || !b.EndsAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("booking %+v, err %v", b, err)
	}
	tue := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	if _, err := s.Book(context.Background(), BookInput{Token: tok, StartsAt: tue, Name: "J", Email: "j@acme.com"}); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("inside the notice: %v", err)
	}
}

// A saved schedule with Friday closed offers no Friday, and a saved zone beats the link's.
func TestSavedHoursReplaceTheDefaultWeek(t *testing.T) {
	s, repo, tok := enabled(t)
	start, _ := slots.NewTimeOfDay(10, 0)
	end, _ := slots.NewTimeOfDay(18, 0)
	var rules []slots.Rule
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday} {
		r, err := slots.NewWeeklyRule(d, start, end)
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, r)
	}
	repo.sched = availability.Schedule{Rules: rules, Zone: "UTC", Settings: &availability.Settings{Duration: SlotDuration, Notice: MinimumNotice}}
	res, err := s.Slots(context.Background(), tok, "UTC")
	if err != nil || len(res.Slots) == 0 {
		t.Fatalf("slots %d, err %v", len(res.Slots), err)
	}
	for _, iv := range res.Slots {
		if iv.Start.Weekday() == time.Friday || iv.Start.Hour() < 10 {
			t.Fatalf("slot %v outside the saved hours", iv)
		}
	}
}

// Settings saved but no weekly rules: the default week still applies, in the saved length.
func TestSettingsWithoutRulesUseTheDefaultWeek(t *testing.T) {
	s, repo, tok := enabled(t)
	repo.sched = availability.Schedule{Zone: "Europe/Berlin", Settings: &availability.Settings{Duration: time.Hour, Notice: 48 * time.Hour}}
	res, err := s.Slots(context.Background(), tok, "UTC")
	if err != nil || len(res.Slots) == 0 {
		t.Fatalf("slots %d, err %v", len(res.Slots), err)
	}
	for _, iv := range res.Slots {
		if iv.End.Sub(iv.Start) != time.Hour || iv.Start.Weekday() == time.Saturday || iv.Start.Weekday() == time.Sunday {
			t.Fatalf("slot %v is not a 60-minute weekday slot", iv)
		}
	}
	if res.Slots[1].Start.Sub(res.Slots[0].Start) != time.Hour {
		t.Fatalf("slots %v and %v are not 60 minutes apart", res.Slots[0], res.Slots[1])
	}
}

// booked seeds a confirmed future booking (id 11, interview 900) under the test link.
func booked(t *testing.T, s *Service, repo *fakeRepo, tok string) Booking {
	t.Helper()
	l, ok, err := repo.ByHash(context.Background(), hashOf(tok))
	if err != nil || !ok {
		t.Fatalf("link: %v", err)
	}
	b := Booking{ID: 11, LinkID: l.ID, UserID: owner, StartsAt: now.AddDate(0, 0, 3), EndsAt: now.AddDate(0, 0, 3).Add(SlotDuration),
		RecruiterName: "Jane", RecruiterEmail: "jane@acme.com", Status: "confirmed"}
	repo.bookings = map[int64]Booking{b.ID: b}
	repo.byIV = map[int64]int64{900: b.ID}
	return b
}

// The candidate cancels from the interview's id, and only their own.
func TestTheCandidateCancelsByInterviewID(t *testing.T) {
	s, repo, tok := enabled(t)
	b := booked(t, s, repo, tok)
	c, err := s.Cancel(context.Background(), CancelInput{UserID: owner, InterviewID: 900})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != b.ID || c.Status != "cancelled" || c.Invited != b.Invited {
		t.Fatalf("cancelled = %+v", c)
	}
	if len(repo.cancels) != 1 || repo.cancels[0].userID != owner || repo.cancels[0].bookingID != b.ID {
		t.Fatalf("repo cancels = %+v", repo.cancels)
	}
	if repo.cancels[0].by != CancelledByCandidate {
		t.Fatalf("cancelled by %q, want the candidate: the recruiter is told of this one", repo.cancels[0].by)
	}
	if _, err := s.Cancel(context.Background(), CancelInput{UserID: owner, InterviewID: 901}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown interview must be ErrNotFound, got %v", err)
	}
	if _, err := s.Cancel(context.Background(), CancelInput{UserID: owner + 1, InterviewID: 900}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("someone else's interview must be ErrNotFound, got %v", err)
	}
	// A second cancellation matches no row.
	if _, err := s.Cancel(context.Background(), CancelInput{UserID: owner, InterviewID: 900}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a second cancel must be ErrNotFound, got %v", err)
	}
}

// A recruiter cancels with the link and the manage token; a wrong token is forbidden, not
// not-found, so a mistyped link is not mistaken for a dead one.
func TestTheRecruiterCancelsWithTheManageToken(t *testing.T) {
	s, repo, tok := enabled(t)
	b := booked(t, s, repo, tok)
	mt := s.ManageToken(b.ID)
	if len(mt) < 22 {
		t.Fatalf("manage token %q is too short to be 128 bits", mt)
	}
	c, err := s.Cancel(context.Background(), CancelInput{Token: tok, BookingID: b.ID, ManageToken: mt})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != b.ID || c.RecruiterEmail != b.RecruiterEmail {
		t.Fatalf("cancelled = %+v", c)
	}
	if len(repo.cancels) != 1 || repo.cancels[0].by != CancelledByRecruiter {
		t.Fatalf("repo cancels = %+v, want the recruiter: they are not told of their own cancellation", repo.cancels)
	}
	b2 := Booking{ID: 12, LinkID: b.LinkID, UserID: owner, StartsAt: now.AddDate(0, 0, 4), EndsAt: now.AddDate(0, 0, 4).Add(SlotDuration),
		RecruiterName: "Jane", RecruiterEmail: "jane@acme.com", Status: "confirmed"}
	repo.bookings[b2.ID] = b2
	if _, err := s.Cancel(context.Background(), CancelInput{Token: tok, BookingID: b2.ID, ManageToken: mt}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a token for another booking must be ErrForbidden, got %v", err)
	}
	if _, err := s.Cancel(context.Background(), CancelInput{Token: tok, BookingID: 99, ManageToken: mt}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown booking on a live link must be ErrNotFound, got %v", err)
	}
	// A lapsed owner's link is 404 before the token is even looked at.
	if _, err := s.Cancel(context.Background(), CancelInput{Token: "nope", BookingID: b2.ID, ManageToken: mt}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown token must be ErrNotFound, got %v", err)
	}
	// The manage token is keyed on the server key, so a dump alone cancels nothing.
	other := New(repo, fakePlans{owner: true}, []byte("another-key"), nil)
	if other.ManageToken(b2.ID) == mt {
		t.Fatal("a different server key derived the same manage token")
	}
}

// The worker names a link in a recruiter's confirmation by its id: the same token the
// recruiter booked through, and nothing once the link is gone.
func TestTokenForLinkAnswersThePublicTokenAndNothingForAGoneLink(t *testing.T) {
	s, repo, tok := enabled(t)
	got, ok, err := s.TokenForLink(context.Background(), repo.link.ID)
	if err != nil || !ok || got != tok {
		t.Fatalf("TokenForLink = %q, %v, %v; want the public token", got, ok, err)
	}
	if _, ok, err := s.TokenForLink(context.Background(), repo.link.ID+1); err != nil || ok {
		t.Fatalf("a gone link = %v, %v; want ok false", ok, err)
	}
}

// The event a booking's key names is the same whichever pass derives it, so a cancellation
// can name the event the invitation minted without having its record.
func TestEventIDIsDerivedFromTheKeyAlone(t *testing.T) {
	key := uuid.MustParse("0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0")
	if got, want := eventID(key), "freehire"+strings.ReplaceAll(key.String(), "-", ""); got != want {
		t.Fatalf("eventID = %q, want %q", got, want)
	}
}

// A grant the worker cannot decrypt fails the one booking, naming no secret; the others
// still go out.
func TestACalendarGrantThatCannotBeDecryptedIsRefusedPerCall(t *testing.T) {
	cipher, err := tokencrypt.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	c := &GoogleCalendar{cipher: cipher}
	when := time.Now().Add(time.Hour)
	err = c.Cancel(context.Background(), Cancellation{BookingID: 1, EventID: "freehirex", refreshTokenEnc: "not-ciphertext"})
	if err == nil || !strings.Contains(err.Error(), "decrypt calendar grant") || strings.Contains(err.Error(), "not-ciphertext") {
		t.Fatalf("cancel with an undecryptable grant = %v; want the decrypt error without the grant", err)
	}
	if _, err := c.Invite(context.Background(), Invitation{BookingID: 1, Event: calsync.InterviewEvent{ID: "freehirex", StartsAt: when, EndsAt: when.Add(time.Minute)}, refreshTokenEnc: "not-ciphertext"}); err == nil {
		t.Fatal("invite with an undecryptable grant must fail")
	}
}
