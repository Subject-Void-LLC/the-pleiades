// The image testcontainers starts on its own account, named here so that CI
// fetches it ahead of the tests like every other.
package testsupport

// ReaperImage is testcontainers' reaper (Ryuk): each test binary starts one
// before its first container, to remove what a killed run leaves behind. No
// code here starts it. It is named so tools/testimages lists it; while
// it was not, every test binary asked Docker Hub for it inside the reaper's
// fixed 60 second wait, and a registry that answered slowly or refused failed
// the whole package (FAILURE_PATTERNS 483).
//
// The version is testcontainers' choice, not ours: TestReaperImageIsTheOneStarted
// fails when an upgrade moves it.
const ReaperImage = "testcontainers/ryuk:0.14.0"
