package ownerproof

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/secretuse"
)

const origin = "https://vault.example.org"

type fixture struct {
	v           Verifier
	a           Access
	tx          Transaction
	record      Enrollment
	issuer, key ed25519.PrivateKey
	client      protocol.CollectedClientData
	rp          string
	flags       byte
	counter     uint32
}

func encode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (f *fixture) signEnrollment(t *testing.T) []byte {
	t.Helper()
	sig, err := f.issuer.Sign(rand.Reader, encode(t, f.record), &ed25519.Options{Context: enrollmentDomain})
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func setup(t *testing.T) *fixture {
	t.Helper()
	root, issuer, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 1, 3: -8, -1: 6, -2: []byte(pub)})
	if err != nil {
		t.Fatal(err)
	}
	pin := Pin{Installation: "test", Origin: origin, TeamID: 2, AccountID: 3, Generation: 1}
	id := contract.AttemptIdentity{TeamID: 2, InitiatorUserID: 3, Kind: db.InitiatorUser}
	f := &fixture{
		issuer: issuer, key: key, rp: "vault.example.org", flags: 5,
		record: Enrollment{Pin: pin, UserHandle: []byte(rand.Text()), CredentialID: []byte(rand.Text()), PublicKey: cose},
		a: Access{
			Mode: contract.AccessClaimed, Origin: origin,
			Run: db.SecretRun{Binding: uuid.New(), Installation: "test", Registration: "registration", Owner: id, ProjectID: 4, TaskID: 7, Attempt: 1, AttemptRevision: 2, Session: execution.SessionRef{ConnectionID: 6, ExternalSessionID: "session"}},
			Credential: principal.Credential{Audience: principal.AudienceBrowser, Account: principal.Account{
				Installation: "test", ID: 3, Status: principal.AccountActive, Role: principal.InstanceMember}},
			Memberships: []principal.Membership{{Installation: "test", Team: 2, Account: 3, Status: principal.MembershipActive, Role: principal.TeamMember}},
			Work:        principal.Work{Installation: "test", Team: 2, Owner: 8, Visibility: principal.VisibilityTeam},
			Destination: principal.Destination{
				Registration: principal.Registration{Installation: "test", Team: 2, Machine: 5, Owner: 3, Device: "registration"},
				Connection:   principal.Connection{ID: 6, Registration: 5},
			},
			Attempt: contract.Attempt{TaskID: 7, Number: 1, Identity: &id, Revision: 2, Phase: "confirmed"},
		},
		tx: Transaction{Revision: uuid.New(), Operation: Use, Review: secretuse.Review{
			Scope: secretuse.Scope{Installation: "test", Registration: "registration", Sandbox: "sandbox",
				TaskID: 7, Attempt: 1, Owner: id, ProjectID: 4,
				Session: execution.SessionRef{ConnectionID: 6, ExternalSessionID: "session"}},
			Receipt: secretuse.Receipt{Ref: uuid.NewString(), State: secretuse.Pending, Expires: time.Now().Add(5 * time.Minute)},
			Key:     "example", Reason: "test", Decision: uuid.NewString(),
			Command: &secretuse.Command{Executable: "/probe", Args: []string{"a", "b c"}, Dir: "/work"},
		}},
	}
	f.v, err = New(root, pin, f.record, f.signEnrollment(t))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) begin(t *testing.T) {
	t.Helper()
	options, err := f.v.Begin(f.a, f.tx)
	if err != nil {
		t.Fatal(err)
	}
	var request protocol.CredentialAssertion
	if err := json.Unmarshal(options, &request); err != nil {
		t.Fatal(err)
	}
	f.client = protocol.CollectedClientData{Type: protocol.AssertCeremony, Origin: origin, Challenge: request.Response.Challenge.String()}
}

// Produce real WebAuthn signed bytes with a disposable in-memory key.
func (f *fixture) assertion(t *testing.T) []byte {
	t.Helper()
	client := encode(t, f.client)
	rp, digest := sha256.Sum256([]byte(f.rp)), sha256.Sum256(client)
	f.counter++
	data := binary.BigEndian.AppendUint32(append(rp[:], f.flags), f.counter)
	sig := ed25519.Sign(f.key, append(data, digest[:]...))
	b64 := base64.RawURLEncoding.EncodeToString
	return encode(t, map[string]any{
		"type": "public-key", "id": b64(f.record.CredentialID), "rawId": b64(f.record.CredentialID),
		"response": map[string]string{"clientDataJSON": b64(client), "authenticatorData": b64(data),
			"signature": b64(sig), "userHandle": b64(f.record.UserHandle)},
	})
}

func TestEnrollmentAuthority(t *testing.T) {
	f := setup(t)
	root := f.issuer.Public().(ed25519.PublicKey)
	pin, sig := f.record.Pin, f.signEnrollment(t)
	next := pin
	next.Generation++
	other := f.record
	other.UserHandle = []byte(rand.Text())
	for _, err := range []error{
		enroll(root, pin, f.record, nil),
		enroll(f.key.Public().(ed25519.PublicKey), pin, f.record, sig),
		enroll(root, next, f.record, sig),
		enroll(root, pin, other, sig),
	} {
		if err != ErrDenied {
			t.Fatal("accepted unsigned, substituted or superseded enrollment")
		}
	}
	for _, insecure := range []string{"http://localhost", "https://127.0.0.1", "mygo://localhost", origin + "/path"} {
		f.record.Pin.Origin = insecure
		if err := enroll(root, f.record.Pin, f.record, f.signEnrollment(t)); err != ErrDenied {
			t.Fatal("accepted unsupported origin")
		}
	}
}

func enroll(root ed25519.PublicKey, p Pin, r Enrollment, sig []byte) error {
	_, err := New(root, p, r, sig)
	return err
}

func TestRequireLiveOwner(t *testing.T) {
	for name, change := range map[string]func(*Access){
		"personal":             func(a *Access) { a.Mode = contract.AccessPersonal },
		"agent":                func(a *Access) { a.Credential.Audience = principal.AudienceAgent },
		"cli":                  func(a *Access) { a.Credential.Audience = principal.AudienceCLI },
		"wrong browser origin": func(a *Access) { a.Origin = "https://other.example.org" },
		"disabled":             func(a *Access) { a.Credential.Account.Status = principal.AccountDisabled },
		"other admin": func(a *Access) {
			a.Credential.Account.ID, a.Memberships[0].Account, a.Destination.Registration.Owner = 8, 8, 8
			a.Credential.Account.Role = principal.InstanceAdmin
		},
		"membership lost":   func(a *Access) { a.Memberships[0].Status = principal.MembershipRemoved },
		"private":           func(a *Access) { a.Work.Visibility = principal.VisibilityPrivate },
		"destination lost":  func(a *Access) { a.Destination.Registration.Owner = 8 },
		"stopped":           func(a *Access) { a.Attempt.Stop.Disposition = db.DispositionStop },
		"legacy":            func(a *Access) { a.Attempt.Identity = nil },
		"initiator changed": func(a *Access) { a.Attempt.Identity.InitiatorUserID++ },
		"wrong project":     func(a *Access) { a.Run.ProjectID++ },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.begin(t)
			change(&f.a)
			if f.v.Verify(f.a, f.tx, f.assertion(t)) != ErrDenied {
				t.Fatal("accepted after access changed")
			}
			if _, err := f.v.Begin(f.a, f.tx); err != ErrDenied {
				t.Fatal("issued without owner access")
			}
		})
	}
}

func TestBoundAssertion(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"RP":               func(f *fixture) { f.rp = "example.org" },
		"origin":           func(f *fixture) { f.client.Origin = "https://vault.example.org:8443" },
		"cross origin":     func(f *fixture) { f.client.CrossOrigin = true },
		"no verification":  func(f *fixture) { f.flags = 1 },
		"no presence":      func(f *fixture) { f.flags = 4 },
		"backup eligible":  func(f *fixture) { f.flags |= 8 },
		"wrong key":        func(f *fixture) { f.key = f.issuer },
		"wrong handle":     func(f *fixture) { f.record.UserHandle[0] ^= 1 },
		"wrong credential": func(f *fixture) { f.record.CredentialID[0] ^= 1 },
		"challenge":        func(f *fixture) { f.client.Challenge = rand.Text() },
		"channel":          func(f *fixture) { f.a.Run.Binding = uuid.New() },
		"attempt revision": func(f *fixture) { f.a.Run.AttemptRevision++; f.a.Attempt.Revision++ },
		"revision":         func(f *fixture) { f.tx.Revision = uuid.New() },
		"decision":         func(f *fixture) { f.tx.Review.Decision += "changed" },
		"reason":           func(f *fixture) { f.tx.Review.Reason += "changed" },
		"expiry":           func(f *fixture) { f.tx.Review.Receipt.Expires = time.Now().Add(time.Minute) },
		"session":          func(f *fixture) { f.tx.Review.Scope.Session.ExternalSessionID += "changed" },
		"machine":          func(f *fixture) { f.a.Destination.Registration.Machine++; f.a.Destination.Connection.Registration++ },
		"sandbox":          func(f *fixture) { f.tx.Review.Scope.Sandbox += "changed" },
		"registration":     func(f *fixture) { f.tx.Review.Scope.Registration += "changed" },
		"project":          func(f *fixture) { f.tx.Review.Scope.ProjectID++; f.a.Run.ProjectID++ },
		"executable":       func(f *fixture) { f.tx.Review.Command.Executable = "/other" },
		"argv":             func(f *fixture) { f.tx.Review.Command.Args[0], f.tx.Review.Command.Args[1] = "a b", "c" },
		"directory":        func(f *fixture) { f.tx.Review.Command.Dir = "/other" },
		"entry":            func(f *fixture) { f.tx.EntryID = "other" },
		"version":          func(f *fixture) { f.tx.EntryVersion++ },
		"revoked":          func(f *fixture) { f.v.Revoke() },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.tx.EntryID, f.tx.EntryVersion = "entry", 1
			f.begin(t)
			change(f)
			if f.v.Verify(f.a, f.tx, f.assertion(t)) != ErrDenied {
				t.Fatal("accepted changed proof or review")
			}
		})
	}
}

func TestOperationIsolation(t *testing.T) {
	for _, op := range []Operation{SupplyOnly, Save, Replace, Delete, Use} {
		t.Run(string(op), func(t *testing.T) {
			f := setup(t)
			f.tx.Operation = op
			if op != Use {
				f.tx.Review.Command = nil
			}
			if op == Replace || op == Delete {
				f.tx.EntryID, f.tx.EntryVersion = "entry", 2
			}
			f.begin(t)
			other := f.tx
			other.Operation = Save
			if op == Save {
				other.Operation = SupplyOnly
			}
			if op == Replace {
				other.Operation = Delete
			}
			if f.v.Verify(f.a, other, f.assertion(t)) != ErrDenied {
				t.Fatal("accepted a different operation")
			}
			f.begin(t)
			if err := f.v.Verify(f.a, f.tx, f.assertion(t)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFreshSingleUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := setup(t)
		f.begin(t)
		first := f.assertion(t)
		f.begin(t)
		if f.v.Verify(f.a, f.tx, first) != ErrDenied {
			t.Fatal("superseded challenge")
		}
		f.begin(t)
		time.Sleep(time.Minute)
		if f.v.Verify(f.a, f.tx, f.assertion(t)) != ErrDenied {
			t.Fatal("expired challenge")
		}
		f = setup(t)
		f.tx.Review.Receipt.Expires = time.Now().Add(time.Second)
		f.begin(t)
		time.Sleep(time.Second)
		if f.v.Verify(f.a, f.tx, f.assertion(t)) != ErrDenied {
			t.Fatal("expired request")
		}
	})
}

func TestOneDecisionWins(t *testing.T) {
	f := setup(t)
	f.begin(t)
	assertion := f.assertion(t)
	var group sync.WaitGroup
	var wins atomic.Int32
	for range 16 {
		group.Go(func() {
			if f.v.Verify(f.a, f.tx, assertion) == nil {
				wins.Add(1)
			}
		})
	}
	group.Wait()
	if wins.Load() != 1 || f.v.Verify(f.a, f.tx, assertion) != ErrDenied {
		t.Fatal("decision must succeed exactly once")
	}
	if _, err := f.v.Begin(f.a, f.tx); err != ErrDenied {
		t.Fatal("reopened a spent decision")
	}
}

func TestSupplyRequiresFreshUse(t *testing.T) {
	f := setup(t)
	command := f.tx.Review.Command
	f.tx.Operation, f.tx.Review.Command = SupplyOnly, nil
	f.begin(t)
	first, supply := f.tx, f.assertion(t)
	if err := f.v.Verify(f.a, f.tx, supply); err != nil {
		t.Fatal(err)
	}
	f.tx.Operation, f.tx.Review.Command = Use, command
	f.tx.Review.Receipt.State = secretuse.Approval
	f.tx.Revision = uuid.New()
	if _, err := f.v.Begin(f.a, f.tx); err != ErrDenied {
		t.Fatal("reused the supply decision")
	}
	f.tx.Review.Decision = uuid.NewString()
	f.begin(t)
	if _, err := f.v.Begin(f.a, first); err != ErrDenied {
		t.Fatal("reissued a stale revision")
	}
	if f.v.Verify(f.a, f.tx, supply) != ErrDenied {
		t.Fatal("reused supply assertion for execution")
	}
	f.begin(t)
	if err := f.v.Verify(f.a, f.tx, f.assertion(t)); err != nil {
		t.Fatal(err)
	}
}
