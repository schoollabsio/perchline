package perchline

import (
	"testing"

	"github.com/schoollabsio/perchline/piwire"
)

// recordingLauncher is a minimal PiLauncher, so the resolution rules can be
// checked without a sidecar process.
type recordingLauncher struct {
	cfg  piwire.LaunchConfig
	sess PiSession
}

func (l *recordingLauncher) Start(cfg piwire.LaunchConfig) (PiSession, error) {
	l.cfg = cfg
	return l.sess, nil
}

// TestResolvePiLauncherPrefersInjected checks the domain's launch seam: an
// injected launcher wins, the installed default is used when none was injected,
// and an uninstalled default reports nil rather than handing back a launcher
// that would fail on first use.
func TestResolvePiLauncherPrefersInjected(t *testing.T) {
	saved := piwire.DefaultLauncher()
	t.Cleanup(func() { piwire.SetDefaultLauncher(saved) })

	injected := &recordingLauncher{}
	if got := resolvePiLauncher(injected); got != piwire.Launcher(injected) {
		t.Fatalf("resolvePiLauncher(injected) = %v, want the injected launcher", got)
	}

	piwire.SetDefaultLauncher(nil)
	if got := resolvePiLauncher(nil); got != nil {
		t.Fatalf("resolvePiLauncher(nil) = %v, want nil when no launcher is installed", got)
	}

	installed := &recordingLauncher{}
	piwire.SetDefaultLauncher(installed)
	got := resolvePiLauncher(nil)
	if got != piwire.Launcher(installed) {
		t.Fatalf("resolvePiLauncher(nil) = %v, want the installed default", got)
	}
	if _, err := got.Start(piwire.LaunchConfig{Binary: "pi"}); err != nil {
		t.Fatalf("Start() = %v, want the installed launcher to drive the session", err)
	}
}
