package web

// webMethods is the set of service methods the browser UI may call.
//
// The bridge works by reflection, so without this list every exported method on
// a registered service would be reachable from the web API the moment it is
// written — including a future method that takes a path or starts a process.
// The list is the seam where a method becomes part of the web surface.
//
// Desktop-only helpers are deliberately absent. The Pick* methods open native
// dialogs, which the headless build cannot show; the browser UI already uses
// the server-side path picker instead (FileService.ListPath).
var webMethods = map[string][]string{
	"InstanceService": {
		"AcceptEULA",
		"Ban",
		"CreateInstance",
		"CrashReportContent",
		"CrashReports",
		"Deop",
		"DeleteInstance",
		"Kick",
		"ListInstances",
		"Logs",
		"LogsFiltered",
		"MCVersions",
		"Op",
		"Pardon",
		"Players",
		"RCONCommand",
		"RestartInstance",
		"SaveAll",
		"Say",
		"SendCommand",
		"SetRCONEnabled",
		"StartInstance",
		"Stats",
		"Status",
		"StopInstance",
		"WhitelistAdd",
		"WhitelistList",
		"WhitelistOff",
		"WhitelistOn",
		"WhitelistRemove",
	},
	"ConfigService": {
		"ListFiles",
		"PropertySchema",
		"ReadFile",
		"SaveServerProperties",
		"ServerProperties",
		"WriteFile",
	},
	"ModpackService": {
		"Export",
		"GetVersions",
		"ImportPrism",
		"ImportServerPack",
		"InspectPrism",
		"InspectServerPack",
		"Install",
		"Search",
		"Sync",
		"Update",
	},
	"BackupService": {
		"Create",
		"Delete",
		"List",
		"Restore",
		"SetBackupInterval",
		"SetBackupKeep",
	},
	"JavaService": {
		"CheckUpdates",
		"Install",
		"List",
		"Remove",
		"Update",
	},
	"ProgressService": {
		"Cancel",
	},
	"SettingsService": {
		"DataDirInfo",
		"Get",
		"Save",
		"SetDataDir",
	},
	"ModsService": {
		"Add",
		"List",
		"Remove",
		"SetEnabled",
	},
	"UpdateService": {
		"Apply",
		"Check",
		"CheckNow",
	},
	"FileService": {
		"ListPath",
	},
}

// methodSet turns the allowlist into a lookup table.
func methodSet(defs map[string][]string) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(defs))
	for service, methods := range defs {
		set := make(map[string]bool, len(methods))
		for _, name := range methods {
			set[name] = true
		}
		out[service] = set
	}
	return out
}
