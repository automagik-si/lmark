package scrub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

const mediaToolDir = "tools/ocr"

type mediaToolFile struct {
	SHA256 string `json:"sha256,omitempty"`
	Link   string `json:"link,omitempty"`
}

type mediaToolManifest struct {
	Version  string                   `json:"version"`
	Packages string                   `json:"packages_sha256"`
	Commands map[string]string        `json:"commands"`
	Versions map[string]string        `json:"versions"`
	Tessdata string                   `json:"tessdata"`
	Files    map[string]mediaToolFile `json:"files"`
}

type mediaTools struct {
	dir      string
	manifest mediaToolManifest
}

func loadMediaTools(ctx context.Context, verifier *os.Root, dir, pin string) (*mediaTools, error) {
	b, err := readFile(verifier, mediaToolDir+"/manifest.json", maxFile)
	if err != nil || digest(b) != pin {
		return nil, errors.New("media tool manifest missing or does not match pin")
	}
	var manifest mediaToolManifest
	if decodeJSON(b, &manifest, true) != nil || manifest.Version != "media-tools/1" ||
		!digestRE.MatchString(manifest.Packages) || manifest.Tessdata != "env/share/tessdata" ||
		len(manifest.Commands) != 3 || len(manifest.Versions) != 3 || len(manifest.Files) > 50000 {
		return nil, errors.New("invalid media tool manifest")
	}
	for _, name := range []string{"ffmpeg", "ffprobe", "tesseract"} {
		rel := "env/bin/" + name
		if manifest.Commands[name] != rel || manifest.Versions[name] == "" ||
			!digestRE.MatchString(manifest.Files[rel].SHA256) {
			return nil, errors.New("media tool executable is not pinned")
		}
	}
	if !digestRE.MatchString(manifest.Files[manifest.Tessdata+"/eng.traineddata"].SHA256) {
		return nil, errors.New("English language data is not pinned")
	}
	tools := &mediaTools{dir: filepath.Join(dir, mediaToolDir), manifest: manifest}
	if err := tools.verify(ctx, verifier); err != nil {
		return nil, err
	}
	return tools, nil
}

func (t *mediaTools) verify(ctx context.Context, verifier *os.Root) error {
	env := mediaToolDir + "/env"
	seen := 0
	err := fs.WalkDir(verifier.FS(), env, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			if info.Mode().Perm()&0o022 != 0 {
				return errors.New("unsafe media tool directory")
			}
			return nil
		}
		rel := strings.TrimPrefix(name, mediaToolDir+"/")
		entry, found := t.manifest.Files[rel]
		if !found {
			return errors.New("unlisted file in media tool environment")
		}
		seen++
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := verifier.Readlink(name)
			if err != nil || entry.SHA256 != "" || target != entry.Link || filepath.IsAbs(target) {
				return errors.New("media tool link does not match pin")
			}
			dest, err := filepath.EvalSymlinks(filepath.Join(t.dir, path.Dir(rel), target))
			if err != nil || !strings.HasPrefix(dest, filepath.Join(t.dir, "env")+string(os.PathSeparator)) {
				return errors.New("media tool link leaves pinned environment")
			}
			return nil
		}
		if entry.Link != "" || !digestRE.MatchString(entry.SHA256) || !info.Mode().IsRegular() ||
			info.Mode()&(os.ModeSetuid|os.ModeSetgid|0o022) != 0 {
			return errors.New("unsafe media tool file")
		}
		return verifyMediaToolFile(verifier, name, info, entry.SHA256)
	})
	if err != nil {
		return err
	}
	if seen != len(t.manifest.Files) {
		return errors.New("media tool environment is incomplete")
	}
	return nil
}

func verifyMediaToolFile(root *os.Root, name string, info fs.FileInfo, pin string) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("media tool file changed during verification")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, opened.Size()+1))
	after, statErr := root.Lstat(name)
	if err != nil || statErr != nil || !os.SameFile(opened, after) || n != after.Size() ||
		opened.ModTime() != after.ModTime() || "sha256:"+hex.EncodeToString(hash.Sum(nil)) != pin {
		return errors.New("media tool file does not match pin")
	}
	return nil
}

func (t *mediaTools) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(t.dir, t.manifest.Commands[name]), args...)
	cmd.Dir = t.dir
	cmd.Env = []string{"LC_ALL=C.UTF-8", "OMP_THREAD_LIMIT=1", "LD_LIBRARY_PATH=" + filepath.Join(t.dir, "env/lib")}
	return cmd
}
