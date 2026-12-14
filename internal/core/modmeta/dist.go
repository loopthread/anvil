package modmeta

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// Forge and NeoForge mods that do not set clientSideOnly in mods.toml
// usually declare their side on the @Mod annotation instead:
// @Mod(value = "...", dist = Dist.CLIENT). mods.toml alone cannot tell
// us that, so when the toml gave no side we scan class files for @Mod
// annotations and read their dist element. Only the annotation counts:
// a both-sides mod class that merely references Dist.CLIENT in its body
// (constant-pool entries, field refs) must not be stripped, which is why
// this parses class-level RuntimeVisibleAnnotations properly instead of
// searching the jar bytes for "CLIENT".

var modAnnotationTypes = map[string]bool{
	"Lnet/minecraftforge/fml/common/Mod;": true,
	"Lnet/neoforged/fml/common/Mod;":      true,
}

const maxClassBytes = 8 << 20

var errBadClass = errors.New("malformed class file")

// applyModAnnotationSide fills in Info.Side from @Mod(dist=...) annotations
// when mods.toml left it unknown. A jar is client-only only when every
// @Mod in it is dist=CLIENT; a single @Mod without dist (defaults to both
// sides) or with dist=DEDICATED_SERVER keeps the whole jar on the server.
func applyModAnnotationSide(r *zip.ReadCloser, info Info) Info {
	if info.Side != SideUnknown {
		return info
	}
	sawClient, sawServer, sawBoth := false, false, false
	for _, f := range r.File {
		if !strings.HasSuffix(f.Name, ".class") {
			continue
		}
		data, err := readClassEntry(f)
		if err != nil {
			continue
		}
		// Cheap pre-filter: the @Mod descriptor must be in the constant
		// pool. Nearly every class in a jar fails this, so most classes
		// are never parsed.
		if !bytes.Contains(data, []byte("fml/common/Mod;")) {
			continue
		}
		dists, err := modAnnotationDists(data)
		if err != nil {
			continue
		}
		for _, d := range dists {
			switch d {
			case "CLIENT":
				sawClient = true
			case "DEDICATED_SERVER", "SERVER":
				sawServer = true
			default: // "" (dist absent) and "BOTH" both load on both sides
				sawBoth = true
			}
		}
		if sawBoth {
			break // cannot become client-only again
		}
	}
	switch {
	case sawBoth, sawClient && sawServer:
		info.Side = SideBoth
	case sawClient:
		info.Side = SideClient
	case sawServer:
		info.Side = SideServer
	}
	return info
}

func readClassEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxClassBytes))
}

type classReader struct {
	data []byte
	pos  int
	utf8 map[uint16]string
}

func (r *classReader) bytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.data) {
		return nil, errBadClass
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, nil
}

func (r *classReader) u1() (byte, error) {
	b, err := r.bytes(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *classReader) u2() (uint16, error) {
	b, err := r.bytes(2)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(b), nil
}

func (r *classReader) u4() (uint32, error) {
	b, err := r.bytes(4)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b), nil
}

func (r *classReader) skip(n int) error {
	_, err := r.bytes(n)
	return err
}

// modAnnotationDists returns the dist element of every @Mod annotation on
// the class ("CLIENT", "DEDICATED_SERVER", ...), or "" for an @Mod with
// no dist element. Non-@Mod annotations are ignored.
func modAnnotationDists(data []byte) ([]string, error) {
	r := &classReader{data: data, utf8: map[uint16]string{}}
	magic, err := r.u4()
	if err != nil || magic != 0xCAFEBABE {
		return nil, errBadClass
	}
	if _, err := r.u2(); err != nil { // minor
		return nil, err
	}
	if _, err := r.u2(); err != nil { // major
		return nil, err
	}
	cpCount, err := r.u2()
	if err != nil {
		return nil, err
	}
	for i := uint16(1); i < cpCount; i++ {
		tag, err := r.u1()
		if err != nil {
			return nil, err
		}
		switch tag {
		case 1: // Utf8
			l, err := r.u2()
			if err != nil {
				return nil, err
			}
			b, err := r.bytes(int(l))
			if err != nil {
				return nil, err
			}
			r.utf8[i] = string(b)
		case 3, 4: // Integer, Float
			if err := r.skip(4); err != nil {
				return nil, err
			}
		case 5, 6: // Long, Double (occupy two slots)
			if err := r.skip(8); err != nil {
				return nil, err
			}
			i++
		case 7, 8, 16, 19, 20: // Class, String, MethodType, Module, Package
			if err := r.skip(2); err != nil {
				return nil, err
			}
		case 9, 10, 11, 12, 17, 18: // refs, NameAndType, Dynamic, InvokeDynamic
			if err := r.skip(4); err != nil {
				return nil, err
			}
		case 15: // MethodHandle
			if err := r.skip(3); err != nil {
				return nil, err
			}
		default:
			return nil, errBadClass
		}
	}
	// access_flags, this_class, super_class
	for range 3 {
		if _, err := r.u2(); err != nil {
			return nil, err
		}
	}
	ifaces, err := r.u2()
	if err != nil {
		return nil, err
	}
	if err := r.skip(int(ifaces) * 2); err != nil {
		return nil, err
	}
	// Fields and methods share a layout; neither can carry the class-level
	// @Mod annotation, so skip both.
	for range 2 {
		count, err := r.u2()
		if err != nil {
			return nil, err
		}
		for range int(count) {
			if err := r.skip(6); err != nil { // access, name, descriptor
				return nil, err
			}
			attrs, err := r.u2()
			if err != nil {
				return nil, err
			}
			for range int(attrs) {
				if _, err := r.u2(); err != nil {
					return nil, err
				}
				l, err := r.u4()
				if err != nil {
					return nil, err
				}
				if err := r.skip(int(l)); err != nil {
					return nil, err
				}
			}
		}
	}
	attrCount, err := r.u2()
	if err != nil {
		return nil, err
	}
	var dists []string
	for range int(attrCount) {
		nameIdx, err := r.u2()
		if err != nil {
			return nil, err
		}
		l, err := r.u4()
		if err != nil {
			return nil, err
		}
		body, err := r.bytes(int(l))
		if err != nil {
			return nil, err
		}
		if r.utf8[nameIdx] != "RuntimeVisibleAnnotations" {
			continue
		}
		sub := &classReader{data: body, utf8: r.utf8}
		found, err := modDistsInAnnotations(sub)
		if err != nil {
			return nil, err
		}
		dists = append(dists, found...)
	}
	return dists, nil
}

type annotationElement struct {
	name      string
	tag       byte
	enumConst string
}

// modDistsInAnnotations parses a RuntimeVisibleAnnotations attribute body
// and returns the dist of each @Mod annotation in it.
func modDistsInAnnotations(r *classReader) ([]string, error) {
	count, err := r.u2()
	if err != nil {
		return nil, err
	}
	var dists []string
	for range int(count) {
		typeIdx, elems, err := parseAnnotation(r)
		if err != nil {
			return nil, err
		}
		if !modAnnotationTypes[r.utf8[typeIdx]] {
			continue
		}
		dist := ""
		for _, e := range elems {
			if e.name == "dist" && e.tag == 'e' {
				dist = e.enumConst
			}
		}
		dists = append(dists, dist)
	}
	return dists, nil
}

func parseAnnotation(r *classReader) (uint16, []annotationElement, error) {
	typeIdx, err := r.u2()
	if err != nil {
		return 0, nil, err
	}
	pairs, err := r.u2()
	if err != nil {
		return 0, nil, err
	}
	elems := make([]annotationElement, 0, pairs)
	for range int(pairs) {
		nameIdx, err := r.u2()
		if err != nil {
			return 0, nil, err
		}
		tag, err := r.u1()
		if err != nil {
			return 0, nil, err
		}
		elem := annotationElement{name: r.utf8[nameIdx], tag: tag}
		if elem.enumConst, err = parseElementValue(r, tag); err != nil {
			return 0, nil, err
		}
		elems = append(elems, elem)
	}
	return typeIdx, elems, nil
}

// parseElementValue skips one element value of the given tag, returning
// the enum constant name for tag 'e'.
func parseElementValue(r *classReader, tag byte) (string, error) {
	switch tag {
	case 'B', 'Z': // byte, boolean
		return "", r.skip(1)
	case 'C', 'S': // char, short
		return "", r.skip(2)
	case 'I', 'F': // int, float
		return "", r.skip(4)
	case 'J', 'D': // long, double
		return "", r.skip(8)
	case 's', 'c': // String, Class
		_, err := r.u2()
		return "", err
	case 'e': // enum: type index, constant index
		if _, err := r.u2(); err != nil {
			return "", err
		}
		constIdx, err := r.u2()
		if err != nil {
			return "", err
		}
		return r.utf8[constIdx], nil
	case '@':
		_, _, err := parseAnnotation(r)
		return "", err
	case '[':
		count, err := r.u2()
		if err != nil {
			return "", err
		}
		for range int(count) {
			t, err := r.u1()
			if err != nil {
				return "", err
			}
			if _, err := parseElementValue(r, t); err != nil {
				return "", err
			}
		}
		return "", nil
	}
	return "", errBadClass
}
