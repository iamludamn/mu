package ui

import "github.com/egoist/mygo/ui"

var cloudIcon = glyph(`<path d="M6.5 18a4.5 4.5 0 0 1-.2-9 6 6 0 0 1 11.6 1A4 4 0 0 1 18 18Z"/>`)

func (a *App) cloudPanel(c *ui.Context, panel ui.Element) {
	s, d := &a.cloud, &a.dialog
	panel.Label("Cloud sync").Padding(20).Gap(12)
	ui.Text(c, "Cloud sync").FontSize(18).FontWeight(650)
	if s.profileURL != "" {
		ui.Text(c, s.profileURL)
		ui.Text(c, "Configured by Mu/sync.json. Restart Mu after changing it.").FontSize(12)
		ui.Text(c, s.status).Label("Sync status").FontSize(12)
	} else if s.request != nil {
		ui.Text(c, s.url)
		ui.Text(c, s.status).Label("Sync status").FontSize(12)
	} else {
		ui.Text(c, "Connect this folder to a Mu notebook to sync its Markdown notes.")
		ui.TextInput(c.Key("cloud-url"), &d.input).Label("Server URL").Placeholder("https://notes.example.com").Autocorrect(false).Capitalize(ui.CapitalizeNone).Height(a.layout.target(36))
		ui.TextInput(c.Key("cloud-token"), &d.token).Password().Label("Bearer token").Placeholder("Bearer token").Autocorrect(false).Capitalize(ui.CapitalizeNone).Height(a.layout.target(36))
	}
	if d.message != "" {
		ui.Text(c, d.message).Role(ui.RoleAlert).FontSize(12)
	}
	ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
		if s.profileURL == "" && s.url != "" {
			ui.Button(c, "Disconnect").OnClick(func() {
				if err := a.disconnectCloud(); err != nil {
					d.message = err.Error()
					return
				}
				d.input, d.token, d.message = "", "", ""
			})
		}
		ui.Button(c, "Close").OnClick(func() { d.token = ""; d.open = false })
		if s.request != nil {
			ui.PrimaryButton(c, "Sync now").OnClick(func() {
				if err := a.Flush(); err != nil {
					d.message = err.Error()
					return
				}
				a.requestCloudSync()
				s.status = "Syncing…"
			})
		} else if s.profileURL == "" {
			ui.PrimaryButton(c, "Connect").Disabled(d.input == "" || d.token == "").OnClick(func() {
				d.message = a.connectCloud(d.input, d.token)
				if a.cloud.request != nil {
					d.token = ""
				}
			})
		}
	})
}
