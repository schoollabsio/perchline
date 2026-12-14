package perchline

import "testing"

// TestShouldLogAdmitsAtOrAboveThreshold pins the documented semantics: the
// configured logLevel is the minimum level emitted — lines at or above it
// (more severe) are admitted, lines below it are dropped.
func TestShouldLogAdmitsAtOrAboveThreshold(t *testing.T) {
	defer func() { logLevel = "info" }()

	// At "info": info and error admitted, debug dropped.
	logLevel = "info"
	if !shouldLog("info") {
		t.Error("info must be admitted at info threshold")
	}
	if !shouldLog("error") {
		t.Error("error must be admitted at info threshold")
	}
	if shouldLog("debug") {
		t.Error("debug must be dropped at info threshold")
	}

	// At "error": only errors admitted.
	logLevel = "error"
	if shouldLog("debug") || shouldLog("info") {
		t.Error("debug and info must be dropped at error threshold")
	}
	if !shouldLog("error") {
		t.Error("error must be admitted at error threshold")
	}

	// At "debug": everything admitted.
	logLevel = "debug"
	if !shouldLog("debug") || !shouldLog("info") || !shouldLog("error") {
		t.Error("debug, info and error must all be admitted at debug threshold")
	}
}
