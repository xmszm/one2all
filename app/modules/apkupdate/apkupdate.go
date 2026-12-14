// Package apkupdate validates an Android package and opens the system installer.
package apkupdate

//mygo:native
type Installer interface {
	// Cache returns an app-private directory, never shared external storage.
	Cache() (string, error)
	// Verify runs off the UI thread and checks package identity, version and signer.
	Verify(path string, tag string) error
	// Present opens Android settings or the installer, never silently installs.
	//mygo:mainthread
	Present(path string) (bool, error)
}
