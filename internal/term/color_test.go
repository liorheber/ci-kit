package term

import "testing"

func TestColorHelpersDoNotPanic(t *testing.T) {
	_ = ColorEnabled()
	_ = Red("x")
	_ = Green("x")
	_ = Yellow("x")
	_ = Cyan("x")
	_ = Bold("x")
	_ = Dim("x")
}
