package index

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cleanwin/internal/scanner"
)

const (
	magicBytes = "CWINIDX1"
	formatVer  = uint32(1)
)

// Meta stores lightweight metadata about a persisted scan index without loading every node.
type Meta struct {
	Root      string    `json:"root"`
	Backend   string    `json:"backend"`
	CreatedAt time.Time `json:"created_at"`
	Files     uint64    `json:"files"`
	Dirs      uint64    `json:"dirs"`
	Bytes     uint64    `json:"total_bytes"`
	NodeCount uint32    `json:"node_count"`
	FilePath  string    `json:"file_path"`
}

// DefaultDir returns %LOCALAPPDATA%\cleanwin\index.
func DefaultDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "cleanwin", "index")
}

// PathForRoot maps a scan root (e.g. "C:\") to a deterministic index file path.
func PathForRoot(dir, root string) string {
	if dir == "" {
		dir = DefaultDir()
	}
	clean := strings.ToLower(filepath.Clean(root))
	var b strings.Builder
	for _, r := range clean {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" {
		name = "root"
	}
	return filepath.Join(dir, name+".cwi")
}

// Save writes tree into a compact binary index file (atomic rename on completion).
func Save(path string, tree *scanner.Tree) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20) // 1 MB write buffer

	writeU32 := func(v uint32) error { return binary.Write(w, binary.LittleEndian, v) }
	writeU64 := func(v uint64) error { return binary.Write(w, binary.LittleEndian, v) }
	writeStr := func(s string) error {
		if err := writeU32(uint32(len(s))); err != nil {
			return err
		}
		_, err := w.WriteString(s)
		return err
	}

	if _, err := w.WriteString(magicBytes); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU32(formatVer); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeStr(tree.Root); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeStr(tree.Backend); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU64(uint64(time.Now().UnixNano())); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU64(tree.Stats.Files); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU64(tree.Stats.Dirs); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU64(tree.Stats.TotalBytes); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := writeU32(uint32(len(tree.Nodes))); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}

	var fixed [37]byte // Parent(4) + Size(8) + TotalSize(8) + ModTime(8) + Flags(1) + NameLen(4) + Reserved(4)
	for i := range tree.Nodes {
		n := &tree.Nodes[i]
		binary.LittleEndian.PutUint32(fixed[0:4], n.Parent)
		binary.LittleEndian.PutUint64(fixed[4:12], n.Size)
		binary.LittleEndian.PutUint64(fixed[12:20], n.TotalSize)
		binary.LittleEndian.PutUint64(fixed[20:28], uint64(n.ModTime))
		fixed[28] = n.Flags
		binary.LittleEndian.PutUint32(fixed[29:33], uint32(len(n.Name)))
		binary.LittleEndian.PutUint32(fixed[33:37], 0)
		if _, err := w.Write(fixed[:]); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
		if len(n.Name) > 0 {
			if _, err := w.WriteString(n.Name); err != nil {
				_ = f.Close()
				_ = os.Remove(tmp)
				return err
			}
		}
	}

	if err := w.Flush(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// ReadMeta reads only the index header from path.
func ReadMeta(path string) (Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 4096)
	m, err := readHeader(r, path)
	return m, err
}

// Load reads a persisted Tree from path in a single sequential pass.
func Load(path string) (*scanner.Tree, Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Meta{}, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)

	meta, err := readHeader(r, path)
	if err != nil {
		return nil, Meta{}, err
	}

	nodes := make([]scanner.Node, meta.NodeCount)
	var fixed [37]byte
	var nameBuf []byte
	for i := uint32(0); i < meta.NodeCount; i++ {
		if _, err := readFull(r, fixed[:]); err != nil {
			return nil, Meta{}, err
		}
		nameLen := binary.LittleEndian.Uint32(fixed[29:33])
		var name string
		if nameLen > 0 {
			if int(nameLen) > cap(nameBuf) {
				nameBuf = make([]byte, nameLen)
			}
			nb := nameBuf[:nameLen]
			if _, err := readFull(r, nb); err != nil {
				return nil, Meta{}, err
			}
			name = string(nb)
		}
		nodes[i] = scanner.Node{
			Parent:  binary.LittleEndian.Uint32(fixed[0:4]),
			Name:    name,
			Size:    binary.LittleEndian.Uint64(fixed[4:12]),
			ModTime: int64(binary.LittleEndian.Uint64(fixed[20:28])),
			Flags:   fixed[28],
		}
	}

	tree := &scanner.Tree{
		Root:    meta.Root,
		Backend: meta.Backend + "+index",
		Nodes:   nodes,
		Stats: scanner.ScanStats{
			Files:      meta.Files,
			Dirs:       meta.Dirs,
			TotalBytes: meta.Bytes,
		},
	}
	tree.Rollup()
	return tree, meta, nil
}

func readHeader(r *bufio.Reader, path string) (Meta, error) {
	var mag [8]byte
	if _, err := readFull(r, mag[:]); err != nil {
		return Meta{}, err
	}
	if string(mag[:]) != magicBytes {
		return Meta{}, errors.New("invalid cleanwin index magic header")
	}
	ver, err := readU32(r)
	if err != nil {
		return Meta{}, err
	}
	if ver != formatVer {
		return Meta{}, fmt.Errorf("unsupported index version %d", ver)
	}
	root, err := readStr(r)
	if err != nil {
		return Meta{}, err
	}
	backend, err := readStr(r)
	if err != nil {
		return Meta{}, err
	}
	createdNano, err := readU64(r)
	if err != nil {
		return Meta{}, err
	}
	files, err := readU64(r)
	if err != nil {
		return Meta{}, err
	}
	dirs, err := readU64(r)
	if err != nil {
		return Meta{}, err
	}
	totalBytes, err := readU64(r)
	if err != nil {
		return Meta{}, err
	}
	nodeCount, err := readU32(r)
	if err != nil {
		return Meta{}, err
	}
	return Meta{
		Root:      root,
		Backend:   backend,
		CreatedAt: time.Unix(0, int64(createdNano)),
		Files:     files,
		Dirs:      dirs,
		Bytes:     totalBytes,
		NodeCount: nodeCount,
		FilePath:  path,
	}, nil
}

func readFull(r *bufio.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func readU32(r *bufio.Reader) (uint32, error) {
	var b [4]byte
	if _, err := readFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}

func readU64(r *bufio.Reader) (uint64, error) {
	var b [8]byte
	if _, err := readFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b[:]), nil
}

func readStr(r *bufio.Reader) (string, error) {
	l, err := readU32(r)
	if err != nil {
		return "", err
	}
	if l == 0 {
		return "", nil
	}
	buf := make([]byte, l)
	if _, err := readFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}
