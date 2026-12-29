package main

// Keep the native accessibility and keyboard state in sync with the last
// accepted settings, including when a user declines a pending dialog.
func (a *desktop) syncChoices() {
	if int(user("SendMessageW", a.modelPicker, 0x147, 0, 0)) != a.view.ModelIndex {
		user("SendMessageW", a.modelPicker, 0x14e, uintptr(a.view.ModelIndex), 0)
	}
	user("SendMessageW", a.buttons[fixModelID], 0xf1, boolWord(a.view.ModelFixed), 0)
	for id := askID; id <= alwaysID; id++ {
		button := a.buttons[id]
		user("SendMessageW", button, 0xf1, boolWord(id-askID == int(a.view.Choice)), 0)
		user("InvalidateRect", button, 0, 0)
	}
}
