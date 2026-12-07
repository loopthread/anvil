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
			return parseModsToml(info, string(data), "neoforge"), nil
		case "META-INF/mods.toml":
			data, err := readEntry(f)
			if err != nil {
				return info, err
			}
			return parseModsToml(info, string(data), "forge"), nil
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
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Version     string                     `json:"version"`
	Environment string                     `json:"environment"`
	Authors     []json.RawMessage          `json:"authors"`
	Depends     map[string]string          `json:"depends"`
	Entrypoints map[string][]json.RawMessage `json:"entrypoints"`
}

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
	info.Side = sideFromEnvironment(meta.Environment, meta.Entrypoints)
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

func sideFromEnvironment(env string, entrypoints map[string][]json.RawMessage) Side {
	switch env {
	case "client":
		return SideClient
	case "server":
		return SideServer
	case "*":
		return SideBoth
	}
	if len(entrypoints) == 0 {
		return SideUnknown
	}
	hasClient := len(entrypoints["client"]) > 0
	hasServer := len(entrypoints["server"]) > 0 || len(entrypoints["main"]) > 0
	switch {
	case hasClient && !hasServer:
		return SideClient
	case hasServer && !hasClient:
		return SideServer
	case hasClient && hasServer:
		return SideBoth
	}
	return SideUnknown
}

type quiltMeta struct {
	QuiltLoader struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Depends []struct {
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
	switch meta.Minecraft.Environment {
	case "client":
		info.Side = SideClient
	case "dedicated_server":
		info.Side = SideServer
	case "*":
		info.Side = SideBoth
	default:
		info.Side = SideUnknown
	}
	return info
}

// parseModsToml extracts the first [[mods]] block from a Forge/NeoForge
// mods.toml. It deliberately implements only the flat subset the format uses
// for identity fields instead of pulling in a TOML parser.
func parseModsToml(info Info, raw, loader string) Info {
	info.Loader = loader
	section := ""
	inFirstMod := false
	depMinecraft := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			section = strings.Trim(line, "[]")
			depMinecraft = false
			if section == "mods" {
				if inFirstMod {
					break
				}
				inFirstMod = true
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
		case inFirstMod && section == "mods":
			switch key {
			case "modId":
				info.ModID = value
			case "displayName":
				info.Name = value
			case "version":
				info.Version = value
			case "authors":
				info.Authors = splitList(value)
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
func tomlString(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if v, err := strconv.Unquote(raw); err == nil {
			return v
		}
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1]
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
