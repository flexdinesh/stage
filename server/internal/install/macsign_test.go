package install

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type codesignCall struct{ name, args string }

// fakeCodesign records commands; fail names the codesign flag that fails.
func fakeCodesign(calls *[]codesignCall, display, fail string) func(context.Context, []string, string, ...string) ([]byte, error) {
	return func(_ context.Context, _ []string, name string, args ...string) ([]byte, error) {
		// args end with the app path; the first is codesign's mode flag.
		*calls = append(*calls, codesignCall{name, strings.Join(args, " ")})
		if len(args) > 0 && args[0] == fail {
			return []byte("codesign: boom\nmore"), errors.New("exit status 1")
		}
		if len(args) > 0 && args[0] == "-dv" {
			return []byte(display), nil
		}
		return nil, nil
	}
}

func signDeps(goos string, calls *[]codesignCall, display, fail string) (Deps, Layout) {
	d := Deps{Platform: Platform{GOOS: goos, GOARCH: "arm64", Home: "/Users/u"}, Run: fakeCodesign(calls, display, fail)}
	l, _ := LayoutFor(d.Platform, "stage", ModeDesktop, "")
	return d, l
}

const stagedApp = "/Users/u/Applications/.stage-1.0.0-x/Stage.app"

func TestSignAppAdHoc(t *testing.T) {
	var calls []codesignCall
	d, l := signDeps("darwin", &calls, "Executable=x\nSignature=adhoc\nTeamIdentifier=not set\n", "")
	if err := signApp(context.Background(), d, l, stagedApp); err != nil {
		t.Fatal(err)
	}
	want := []codesignCall{
		{codesignPath, "-dv " + stagedApp},
		{codesignPath, "--force --sign - " + stagedApp},
		{codesignPath, "--verify --strict " + stagedApp},
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls %v, want %v", calls, want)
	}
}

func TestSignAppUnsignedBundle(t *testing.T) {
	// codesign -dv fails on a bundle with no signature: sign it.
	var calls []codesignCall
	d, l := signDeps("darwin", &calls, "", "-dv")
	if err := signApp(context.Background(), d, l, stagedApp); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[1].args != "--force --sign - "+stagedApp {
		t.Fatalf("calls %v", calls)
	}
}

func TestSignAppSkipsDeveloperID(t *testing.T) {
	var calls []codesignCall
	d, l := signDeps("darwin", &calls, "Authority=Developer ID Application: Org (ABCDE12345)\nTeamIdentifier=ABCDE12345\n", "")
	if err := signApp(context.Background(), d, l, stagedApp); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].args != "-dv "+stagedApp {
		t.Fatalf("a Developer ID app was re-signed: %v", calls)
	}
}

func TestSignAppFailures(t *testing.T) {
	for _, fail := range []string{"--force", "--verify"} {
		var calls []codesignCall
		d, l := signDeps("darwin", &calls, "TeamIdentifier=not set\n", fail)
		err := signApp(context.Background(), d, l, stagedApp)
		var ie *Error
		if !errors.As(err, &ie) || ie.Code != CodeFailed || ie.Fix != signFix || !strings.Contains(err.Error(), "codesign: boom") {
			t.Fatalf("%s: err %v", fail, err)
		}
	}
}

func TestSignAppOnlyMacDesktop(t *testing.T) {
	var calls []codesignCall
	d, l := signDeps("linux", &calls, "", "")
	if err := signApp(context.Background(), d, l, stagedApp); err != nil || len(calls) != 0 {
		t.Fatalf("linux: err %v calls %v", err, calls)
	}
	d, l = signDeps("darwin", &calls, "", "")
	l.Mode = ModeHeadless
	if err := signApp(context.Background(), d, l, stagedApp); err != nil || len(calls) != 0 {
		t.Fatalf("headless: err %v calls %v", err, calls)
	}
}
