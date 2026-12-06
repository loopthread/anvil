package instance

// PropertySpec describes one server.properties key for the GUI editor.
type PropertySpec struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"` // bool | int | string | enum
	Default     string   `json:"default"`
	Group       string   `json:"group"`
	Description string   `json:"description"`
	Options     []string `json:"options,omitempty"`
	Managed     bool     `json:"managed"`
}

// PropertySchema returns the known server.properties keys in display order.
// Keys that are not listed here are still editable; the GUI shows them in an
// "Other" group as plain text.
func PropertySchema() []PropertySpec {
	out := make([]PropertySpec, len(propertySchema))
	copy(out, propertySchema)
	return out
}

var propertySchema = []PropertySpec{
	// Network
	{Key: "server-port", Type: "int", Default: "25565", Group: "Network", Managed: true,
		Description: "Game port the server listens on. Anvil sets this from the instance configuration."},
	{Key: "server-ip", Type: "string", Default: "", Group: "Network",
		Description: "Bind address. Leave empty to listen on all interfaces."},
	{Key: "online-mode", Type: "bool", Default: "true", Group: "Network",
		Description: "Verify players against Mojang accounts. Disable only for offline testing."},
	{Key: "max-players", Type: "int", Default: "20", Group: "Network",
		Description: "Maximum number of players online at once."},
	{Key: "network-compression-threshold", Type: "int", Default: "256", Group: "Network",
		Description: "Compress packets larger than this many bytes. -1 disables compression."},
	{Key: "prevent-proxy-connections", Type: "bool", Default: "false", Group: "Network",
		Description: "Reject players whose IP does not match their Mojang account."},
	{Key: "enable-status", Type: "bool", Default: "true", Group: "Network",
		Description: "Answer server list pings."},
	{Key: "hide-online-players", Type: "bool", Default: "false", Group: "Network",
		Description: "Hide the player list in the server list ping."},
	{Key: "player-idle-timeout", Type: "int", Default: "0", Group: "Network",
		Description: "Kick idle players after this many minutes. 0 disables the timeout."},
	{Key: "motd", Type: "string", Default: "", Group: "Network", Managed: true,
		Description: "Message shown in the server list. Anvil sets this from the instance name."},

	// RCON
	{Key: "enable-rcon", Type: "bool", Default: "true", Group: "RCON", Managed: true,
		Description: "Enable the RCON remote console. Anvil needs this for console commands."},
	{Key: "rcon.port", Type: "int", Default: "25575", Group: "RCON", Managed: true,
		Description: "RCON port. Anvil sets this from the instance configuration."},
	{Key: "rcon.password", Type: "string", Default: "", Group: "RCON", Managed: true,
		Description: "RCON password. Anvil generates and manages this."},
	{Key: "broadcast-rcon-to-ops", Type: "bool", Default: "true", Group: "RCON",
		Description: "Show RCON commands in chat for operators."},

	// Gameplay
	{Key: "difficulty", Type: "enum", Default: "normal", Group: "Gameplay",
		Options:     []string{"peaceful", "easy", "normal", "hard"},
		Description: "World difficulty."},
	{Key: "gamemode", Type: "enum", Default: "survival", Group: "Gameplay",
		Options:     []string{"survival", "creative", "adventure", "spectator"},
		Description: "Default game mode for new players."},
	{Key: "hardcore", Type: "bool", Default: "false", Group: "Gameplay",
		Description: "Hardcore mode: players are banned on death."},
	{Key: "pvp", Type: "bool", Default: "true", Group: "Gameplay",
		Description: "Allow players to damage each other."},
	{Key: "allow-flight", Type: "bool", Default: "false", Group: "Gameplay",
		Description: "Allow players to fly. Required by many mods that add flight."},
	{Key: "enable-command-block", Type: "bool", Default: "false", Group: "Gameplay",
		Description: "Enable command blocks."},
	{Key: "op-permission-level", Type: "enum", Default: "4", Group: "Gameplay",
		Options:     []string{"1", "2", "3", "4"},
		Description: "Default permission level for operators."},
	{Key: "force-gamemode", Type: "bool", Default: "false", Group: "Gameplay",
		Description: "Force players into the default game mode on join."},
	{Key: "spawn-monsters", Type: "bool", Default: "true", Group: "Gameplay",
		Description: "Allow hostile mobs to spawn."},
	{Key: "max-world-size", Type: "int", Default: "29999984", Group: "Gameplay",
		Description: "Maximum world border radius in blocks."},
	{Key: "rate-limit", Type: "int", Default: "0", Group: "Gameplay",
		Description: "Maximum packets per second per player. 0 disables the limit."},

	// World
	{Key: "level-name", Type: "string", Default: "world", Group: "World",
		Description: "Name of the world directory."},
	{Key: "level-seed", Type: "string", Default: "", Group: "World",
		Description: "Seed for world generation. Empty picks a random seed."},
	{Key: "level-type", Type: "string", Default: "minecraft:normal", Group: "World",
		Description: "World generator preset (for example minecraft:flat)."},
	{Key: "generate-structures", Type: "bool", Default: "true", Group: "World",
		Description: "Generate structures such as villages and strongholds."},
	{Key: "allow-nether", Type: "bool", Default: "true", Group: "World",
		Description: "Allow players to travel to the Nether."},
	{Key: "spawn-protection", Type: "int", Default: "16", Group: "World",
		Description: "Radius around spawn where only operators can build. 0 disables it."},
	{Key: "view-distance", Type: "int", Default: "10", Group: "World",
		Description: "Server-side render distance in chunks."},
	{Key: "simulation-distance", Type: "int", Default: "10", Group: "World",
		Description: "Distance in chunks where entities and blocks keep ticking."},
	{Key: "max-tick-time", Type: "int", Default: "60000", Group: "World",
		Description: "Watchdog timeout in milliseconds. -1 disables the watchdog."},
	{Key: "sync-chunk-writes", Type: "bool", Default: "true", Group: "World",
		Description: "Synchronize chunk writes to disk."},
	{Key: "entity-broadcast-range-percentage", Type: "int", Default: "100", Group: "World",
		Description: "Percentage of the default entity broadcast range."},

	// Players
	{Key: "white-list", Type: "bool", Default: "false", Group: "Players",
		Description: "Only allow whitelisted players to join."},
	{Key: "enforce-whitelist", Type: "bool", Default: "false", Group: "Players",
		Description: "Kick players who are not on the whitelist."},
	{Key: "enforce-secure-profile", Type: "bool", Default: "true", Group: "Players",
		Description: "Require players to have a signed chat profile."},

	// Resource pack
	{Key: "resource-pack", Type: "string", Default: "", Group: "Resource pack",
		Description: "URL of a resource pack players are offered."},
	{Key: "resource-pack-sha1", Type: "string", Default: "", Group: "Resource pack",
		Description: "SHA-1 checksum of the resource pack."},
	{Key: "require-resource-pack", Type: "bool", Default: "false", Group: "Resource pack",
		Description: "Kick players who decline the resource pack."},

	// Other
	{Key: "enable-query", Type: "bool", Default: "false", Group: "Other",
		Description: "Enable the GameSpy4 query protocol."},
	{Key: "query.port", Type: "int", Default: "25565", Group: "Other",
		Description: "Port used by the query protocol."},
	{Key: "enable-jmx-monitoring", Type: "bool", Default: "false", Group: "Other",
		Description: "Expose MBeans for JMX monitoring."},
	{Key: "use-native-transport", Type: "bool", Default: "true", Group: "Other",
		Description: "Use platform-specific packet optimizations."},
	{Key: "bug-report-link", Type: "string", Default: "", Group: "Other",
		Description: "URL shown in the disconnect screen for bug reports."},
	{Key: "text-filtering-config", Type: "string", Default: "", Group: "Other",
		Description: "Chat filtering configuration."},
}
