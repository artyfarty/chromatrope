// The television client is a shell: it hosts a renderer, handles the remote, and integrates with
// Android's screensaver machinery. Whether the renderer inside it stays a WebView or becomes native
// is a decision made on measurements — see docs/adr/0001-rendering-engine.md — and either way this
// shell is required.
plugins {
	id("com.android.application") version "9.1.1" apply false
}
