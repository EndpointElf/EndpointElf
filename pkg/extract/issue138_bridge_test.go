package extract

// PinGoCommandForTest pins PATH/GOROOT/GOTOOLCHAIN the same way Extract loads
// packages. Tests that call packages.Load directly use this bridge. It lives
// in a test file so it is not part of the production extract API.
func PinGoCommandForTest() (restore func(), userSetToolchain bool) {
	return pinGoCommand()
}
