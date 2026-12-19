package update

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

type stubUpdateEngine struct {
	release       *updater.Release
	checkError    error
	downloadError error
	restartError  error
	steps         *[]string
}

func (e *stubUpdateEngine) Check(context.Context) (*updater.Release, error) {
	*e.steps = append(*e.steps, "check")
	return e.release, e.checkError
}

func (e *stubUpdateEngine) DownloadAndInstall(context.Context) error {
	*e.steps = append(*e.steps, "download")
	return e.downloadError
}

func (e *stubUpdateEngine) Restart(context.Context) error {
	*e.steps = append(*e.steps, "restart")
	return e.restartError
}

func TestUpdateService(t *testing.T) {
	remoteFailure := errors.New("private upstream details")
	const version = "2.0.0-beta.2"
	for _, tt := range []struct {
		name          string
		hasUpdate     bool
		secondCheck   bool
		checkError    error
		consent       string
		userDataBusy  bool
		downloadError error
		restartError  error
		wantError     error
		wantSteps     []string
		wantStages    []string
	}{
		{name: "up to date", wantSteps: []string{"check"}},
		{name: "only checks without consent", hasUpdate: true, wantSteps: []string{"check"}},
		{name: "wrong consent", hasUpdate: true, consent: "2.0.0", wantError: errUpdateConfirmAgain, wantSteps: []string{"check"}},
		{name: "prior offer invalidated when next check is empty", hasUpdate: true, secondCheck: true, consent: version, wantError: errUpdateConfirmAgain, wantSteps: []string{"check", "check"}},
		{name: "check error", checkError: remoteFailure, wantError: errUpdateCheck, wantSteps: []string{"check"}},
		{name: "does not interrupt broker or database work", hasUpdate: true, consent: version, userDataBusy: true, wantError: errUpdateBusy, wantSteps: []string{"check", "acquire"}},
		{name: "verification or download failure releases the user data lock", hasUpdate: true, consent: version, downloadError: remoteFailure, wantError: errUpdateInstall, wantSteps: []string{"check", "acquire", "download", "release"}, wantStages: []string{"download"}},
		{name: "cannot spawn helper, releases the user data lock", hasUpdate: true, consent: version, restartError: remoteFailure, wantError: errUpdateRestart, wantSteps: []string{"check", "acquire", "download", "restart", "release"}, wantStages: []string{"download", "restart"}},
		{name: "only confirmed verified update restarts and keeps the user data lock", hasUpdate: true, consent: version, wantSteps: []string{"check", "acquire", "download", "restart"}, wantStages: []string{"download", "restart"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var steps, stages []string
			engine := &stubUpdateEngine{checkError: tt.checkError, downloadError: tt.downloadError, restartError: tt.restartError, steps: &steps}
			if tt.hasUpdate {
				engine.release = &updater.Release{Version: version}
			}
			s := &UpdateService{
				engine: engine,
				beginExclusive: func() (func(), bool) {
					steps = append(steps, "acquire")
					return func() { steps = append(steps, "release") }, !tt.userDataBusy
				},
				emit: func(p Progress) { stages = append(stages, p.Stage) },
			}
			offer, err := s.Check(t.Context())
			switch {
			case tt.checkError != nil:
				if !errors.Is(err, tt.wantError) || offer != nil {
					t.Fatalf("check = %+v, %v", offer, err)
				}
			case tt.hasUpdate:
				if err != nil || offer == nil || offer.Version != version {
					t.Fatalf("check = %+v, %v; want version %s", offer, err, version)
				}
			default:
				if err != nil || offer != nil {
					t.Fatalf("check = %+v, %v; want no update", offer, err)
				}
			}
			if tt.secondCheck {
				engine.release = nil
				if offer, err = s.Check(t.Context()); err != nil || offer != nil {
					t.Fatalf("second check = %+v, %v", offer, err)
				}
			}
			if tt.consent != "" {
				if err := s.Install(t.Context(), tt.consent); !errors.Is(err, tt.wantError) {
					t.Fatalf("install error = %v; want %v", err, tt.wantError)
				}
				if tt.wantError == nil && !errors.Is(s.Install(t.Context(), tt.consent), errUpdateBusy) {
					t.Fatal("duplicate install was not blocked")
				}
			}
			if !reflect.DeepEqual(steps, tt.wantSteps) || !reflect.DeepEqual(stages, tt.wantStages) {
				t.Fatalf("steps/stages = %v / %v; want %v / %v", steps, stages, tt.wantSteps, tt.wantStages)
			}
		})
	}
}

func TestSupportsAppUpdate(t *testing.T) {
	const bundle = "/Applications/Fireball Outcome.app/Contents/MacOS/fireball"
	for _, tt := range []struct {
		version, platform, arch, path string
		want                          bool
	}{
		{"2.0.0-beta.2", "darwin", "arm64", bundle, true},
		{"2.0.0", "darwin", "amd64", bundle, true},
		{"2.0.0", "darwin", "arm64", "/tmp/fireball", false},
		{"0.0.0-dev", "darwin", "arm64", bundle, false},
		{"2.0.0", "windows", "amd64", "fireball.exe", true},
		{"2.0.0", "windows", "arm64", "fireball.exe", false},
		{"2.0.0", "linux", "amd64", "/tmp/fireball", false},
	} {
		if got := SupportsAppUpdate(tt.version, tt.platform, tt.arch, tt.path); got != tt.want {
			t.Errorf("SupportsAppUpdate(%q,%q,%q,%q) = %t, want %t", tt.version, tt.platform, tt.arch, tt.path, got, tt.want)
		}
	}
}

func TestUpdateServiceDisabled(t *testing.T) {
	s := &UpdateService{}
	if offer, err := s.Check(t.Context()); offer != nil || !errors.Is(err, errUpdateUnsupported) {
		t.Fatalf("check = %+v, %v; want unsupported", offer, err)
	}
	s.unavailable = true
	if offer, err := s.Check(t.Context()); offer != nil || !errors.Is(err, errUpdateCheck) {
		t.Fatalf("check = %+v, %v; want configuration check error", offer, err)
	}
}
