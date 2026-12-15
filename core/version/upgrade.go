package version

// Upgrade is a bounded response, never a command, URL, or executable path.
// Clients map result codes to local copy instead of rendering remote errors.
type Upgrade struct {
	Running string `json:"running"`
	Target  string `json:"target,omitempty"`
	Result  string `json:"result"`
}
