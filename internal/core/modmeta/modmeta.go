// Package modmeta reads metadata from Minecraft mod jars (Fabric, Quilt,
// Forge, NeoForge and legacy Forge).
package modmeta

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// Side is where a mod needs to be installed.
type Side string

const (
	SideBoth    Side = "both"
	SideClient  Side = "client"
	SideServer  Side = "server"
	SideUnknown Side = "unknown"
)

// Info describes one mod jar.
type Info struct {
	FileName         string
	ModID            string
	Name             string
	Version          string
	Authors          []string
	Loader           string // fabric, quilt, forge, neoforge, ""
	Side             Side
	MinecraftVersion string // declared MC constraint, best effort
}

// maxMetadataBytes caps how much of a metadata entry is read.
const maxMetadataBytes = 4 << 20

// Inspect reads a mod jar. A jar without recognised metadata still returns a
// useful Info (file name as the display name).
func Inspect(path string) (Info, error) {
	info := Info{
		FileName: filepath.Base(path),
		Name:     displayName(filepath.Base(path)),
		Side:     SideUnknown,
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		return info, err
	}
	defer r.Close()
	for _, f := range r.File {
		switch f.Name {
		case "fabric.mod.json":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return parseFabric(info, data), nil
		case "quilt.mod.json":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return parseQuilt(info, data), nil
		case "META-INF/neoforge.mods.toml":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return applyModAnnotationSide(r, parseModsToml(info, string(data), "neoforge")), nil
		case "META-INF/mods.toml":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return applyModAnnotationSide(r, parseModsToml(info, string(data), "forge")), nil
		case "mcmod.info":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return parseMCMODInfo(info, data), nil
		}
	}
	return info, nil
}

func displayName(file string) string {
	file = strings.TrimSuffix(file, ".disabled")
	file = strings.TrimSuffix(file, ".jar")
	return file
}

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxMetadataBytes))
}

type fabricMeta struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Environment string            `json:"environment"`
	Authors     []json.RawMessage `json:"authors"`
	Depends     map[string]string `json:"depends"`
	// Entrypoint values may be an array, a bare string or an object
	// depending on the loader, so keep them raw and test presence only.
	Entrypoints map[string]json.RawMessage `json:"entrypoints"`
}

var (
	fabricClientEntrypoints = []string{"client"}
	fabricServerEntrypoints = []string{"main", "server"}
	quiltClientEntrypoints  = []string{"client", "client_init"}
	quiltServerEntrypoints  = []string{"main", "init", "server", "server_init", "dedicated_server", "dedicated_server_init"}
)

func parseFabric(info Info, data []byte) Info {
	var meta fabricMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return info
	}
	info.Loader = "fabric"
	info.ModID = meta.ID
	info.Version = meta.Version
	if meta.Name != "" {
		info.Name = meta.Name
	}
	info.Authors = authorNames(meta.Authors)
	info.MinecraftVersion = meta.Depends["minecraft"]
	info.Side = sideFromEnvironment(meta.Environment, meta.Entrypoints, fabricClientEntrypoints, fabricServerEntrypoints)
	return info
}

func authorNames(raw []json.RawMessage) []string {
	out := []string{}
	for _, item := range raw {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			if s != "" {
				out = append(out, s)
			}
			continue
		}
		var obj struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(item, &obj); err == nil && obj.Name != "" {
			out = append(out, obj.Name)
		}
	}
	return out
}

// entrypointPresent reports whether an entrypoint value names at least
// one entrypoint (a non-empty array, a bare string/class name, or an
// {adapter, value} object).
func entrypointPresent(raw json.RawMessage) bool {
	switch s := strings.TrimSpace(string(raw)); s {
	case "", "null", "[]", "{}":
		return false
	}
	return true
}

// sideFromEntrypoints infers the side from which entrypoint kinds are
// declared. The second result is false when no recognised entrypoint kind
// is present (custom keys such as "modmenu" say nothing about the side).
func sideFromEntrypoints(entrypoints map[string]json.RawMessage, clientKeys, serverKeys []string) (Side, bool) {
	hasClient, hasServer := false, false
	for key, raw := range entrypoints {
		if !entrypointPresent(raw) {
			continue
		}
		if containsString(clientKeys, key) {
			hasClient = true
		}
		if containsString(serverKeys, key) {
			hasServer = true
		}
	}
	switch {
	case hasClient && hasServer:
		return SideBoth, true
	case hasClient:
		return SideClient, true
	case hasServer:
		return SideServer, true
	}
	return SideUnknown, false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// sideFromEnvironment resolves a metadata environment value. An explicit
// client/server environment is authoritative. The wildcard (and a missing
// environment, which defaults to the wildcard) still lets the entrypoints
// refine it: a mod that declares only a client entrypoint does nothing on
// a dedicated server, so it is client-only for stripping purposes even
// when its environment says "*".
func sideFromEnvironment(env string, entrypoints map[string]json.RawMessage, clientKeys, serverKeys []string) Side {
	switch env {
	case "client":
		return SideClient
	case "server", "dedicated_server":
		return SideServer
	case "*":
		if side, ok := sideFromEntrypoints(entrypoints, clientKeys, serverKeys); ok {
			return side
		}
		return SideBoth
	}
	if side, ok := sideFromEntrypoints(entrypoints, clientKeys, serverKeys); ok {
		return side
	}
	return SideUnknown
}

type quiltMeta struct {
	QuiltLoader struct {
		ID       string `json:"id"`
		Version  string `json:"version"`
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		// Entrypoint values may be a bare string or an array (see the
		// Quilt specification), so keep them raw and test presence only.
		Entrypoints map[string]json.RawMessage `json:"entrypoints"`
		Depends     []struct {
			ID       string `json:"id"`
			Versions string `json:"versions"`
		} `json:"depends"`
	} `json:"quilt_loader"`
	Minecraft struct {
		Environment string `json:"environment"`
	} `json:"minecraft"`
}

func parseQuilt(info Info, data []byte) Info {
	var meta quiltMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return info
	}
	info.Loader = "quilt"
	info.ModID = meta.QuiltLoader.ID
	info.Version = meta.QuiltLoader.Version
	if meta.QuiltLoader.Metadata.Name != "" {
		info.Name = meta.QuiltLoader.Metadata.Name
	}
	for _, d := range meta.QuiltLoader.Depends {
		if d.ID == "minecraft" {
			info.MinecraftVersion = d.Versions
		}
	}
	// Quilt entrypoints use init/client_init/server_init (or the
	// Fabric-style main/client), so a client_init-only mod is client-only
	// even when it declares no minecraft.environment.
	info.Side = sideFromEnvironment(meta.Minecraft.Environment, meta.QuiltLoader.Entrypoints, quiltClientEntrypoints, quiltServerEntrypoints)
	return info
}

// parseModsToml extracts the first [[mods]] block from a Forge/NeoForge
// mods.toml. It deliberately implements only the flat subset the format uses
// for identity fields instead of pulling in a TOML parser.
func parseModsToml(info Info, raw, loader string) Info {
	info.Loader = loader
	section := ""
	modsBlocks := 0
	depMinecraft := false
	clientSideOnly := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			section = strings.Trim(line, "[]")
			depMinecraft = false
			if section == "mods" {
				modsBlocks++
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = tomlString(strings.TrimSpace(value))
		switch {
		case section == "" && key == "clientSideOnly":
			// Top-level file property: when true the loader skips every
			// mod in this file on a dedicated server. This is the
			// documented way Forge client-only mods declare themselves;
			// a dependency's side=CLIENT only says where that
			// dependency must be present, not where the mod runs.
			clientSideOnly = value == "true"
		case section == "mods" && modsBlocks == 1:
			switch key {
			case "modId":
				info.ModID = value
			case "displayName":
				info.Name = value
			case "version":
				info.Version = value
			case "authors":
				info.Authors = splitList(value)
			case "side":
				// Not part of the current Forge/NeoForge schema, but
				// some mods declare it in their [[mods]] block; honour
				// the author's stated intent when present.
				switch strings.ToUpper(value) {
				case "CLIENT":
					info.Side = SideClient
				case "SERVER":
					info.Side = SideServer
				case "BOTH":
					info.Side = SideBoth
				}
			}
		case strings.HasPrefix(section, "dependencies."):
			switch key {
			case "modId":
				depMinecraft = value == "minecraft"
			case "versionRange":
				if depMinecraft {
					info.MinecraftVersion = value
				}
			}
		}
	}
	if clientSideOnly {
		info.Side = SideClient
	}
	return info
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// tomlString decodes a single-line TOML value into a plain string.
// A trailing comment after a quoted string or a bare value is dropped, so
// `side="CLIENT" # client only` still reads as CLIENT.
func tomlString(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, `"""`) || strings.HasPrefix(raw, "'''") {
		// Multiline strings are outside the flat subset this parser
		// handles; return the raw text as before.
		return raw
	}
	if strings.HasPrefix(raw, "\"") {
		for i := 1; i < len(raw); i++ {
			if raw[i] == '\\' {
				i++
				continue
			}
			if raw[i] == '"' {
				if v, err := strconv.Unquote(raw[:i+1]); err == nil {
					return v
				}
				return raw[1:i]
			}
		}
		return raw
	}
	if strings.HasPrefix(raw, "'") {
		if end := strings.Index(raw[1:], "'"); end >= 0 {
			return raw[1 : 1+end]
		}
		return raw
	}
	if idx := strings.Index(raw, " #"); idx >= 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	return raw
}

type mcmodInfoEntry struct {
	ModID          string   `json:"modid"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	AuthorList     []string `json:"authorList"`
	ClientSideOnly bool     `json:"clientSideOnly"`
	ServerSideOnly bool     `json:"serverSideOnly"`
}

func parseMCMODInfo(info Info, data []byte) Info {
	info.Loader = "forge"
	var entries []mcmodInfoEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		var wrapper struct {
			ModList []mcmodInfoEntry `json:"modList"`
		}
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return info
		}
		entries = wrapper.ModList
	}
	if len(entries) == 0 {
		return info
	}
	e := entries[0]
	info.ModID = e.ModID
	info.Version = e.Version
	info.Authors = e.AuthorList
	if e.Name != "" {
		info.Name = e.Name
	}
	switch {
	case e.ClientSideOnly:
		info.Side = SideClient
	case e.ServerSideOnly:
		info.Side = SideServer
	default:
		info.Side = SideBoth
	}
	return info
}

// ClientOnly reports whether a mod is known to be client-only.
func (i Info) ClientOnly() bool {
	return i.Side == SideClient
}

// String is a short human description, handy for logs.
func (i Info) String() string {
	name := i.Name
	if i.Version != "" {
		name += " " + i.Version
	}
	return fmt.Sprintf("%s (%s)", name, i.FileName)
}
