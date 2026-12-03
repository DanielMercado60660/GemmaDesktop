package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf8"
)

type SearchOptions struct {
	Query string
	Regex bool
	Glob  string
	Limit int
}

type gitignoreRule struct {
	pattern string
	dirOnly bool
	hasSlash bool
}

func (w *Workspace) loadGitignore() []gitignoreRule {
	f, err := w.ReadLimit(".gitignore", 64<<10)
	if err != nil {
		return nil
	}
	var rules []gitignoreRule
	for _, raw := range strings.Split(f.Content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		dirOnly := strings.HasSuffix(line, "/")
		line = strings.TrimSuffix(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		rules = append(rules, gitignoreRule{
			pattern:  line,
			dirOnly:  dirOnly,
			hasSlash: strings.Contains(line, "/"),
		})
	}
	return rules
}

func matchGitignore(rules []gitignoreRule, relPath, name string, isDir bool) bool {
	for _, r := range rules {
		if r.dirOnly && !isDir {
			continue
		}
		target := name
		if r.hasSlash {
			target = relPath
		}
		if ok, _ := path.Match(r.pattern, target); ok {
			return true
		}
	}
	return false
}

func matchSearchGlob(glob, relPath, name string) bool {
	if glob == "" {
		return true
	}
	if strings.Contains(glob, "/") {
		if strings.HasPrefix(glob, "**/") {
			sub := strings.TrimPrefix(glob, "**/")
			if ok, _ := path.Match(sub, name); ok {
				return true
			}
			if ok, _ := path.Match(sub, relPath); ok {
				return true
			}
		}
		ok, _ := path.Match(glob, relPath)
		return ok
	}
	ok, _ := path.Match(glob, name)
	return ok
}

type sharedRoot struct {
	root *os.Root
	refs atomic.Int32
}

func newSharedRoot(r *os.Root) *sharedRoot {
	sr := &sharedRoot{root: r}
	sr.refs.Store(1)
	return sr
}

func (s *sharedRoot) acquire() { s.refs.Add(1) }
func (s *sharedRoot) release() {
	if s.refs.Add(-1) == 0 {
		_ = s.root.Close()
	}
}

func openSubRoot(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("directory required; symlinks are not followed")
	}
	next, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := next.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = next.Close()
		return nil, ErrConflict
	}
	return next, nil
}

type searchCandidate struct {
	index   int
	relPath string
	base    string
	sr      *sharedRoot
}

type searchFileResult struct {
	index   int
	matches []Match
	hitCap  bool
}

func (w *Workspace) Search(ctx context.Context, dir, query string, useRegex bool, limit int) (SearchResult, error) {
	return w.SearchWithOptions(ctx, dir, SearchOptions{
		Query: query,
		Regex: useRegex,
		Limit: limit,
	})
}

func (w *Workspace) SearchWithOptions(ctx context.Context, dir string, opts SearchOptions) (SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if opts.Query == "" {
		return SearchResult{}, errors.New("query is required")
	}
	if len(opts.Query) > 4096 {
		return SearchResult{}, errors.New("query too long")
	}
	if len(opts.Glob) > 256 || strings.ContainsRune(opts.Glob, 0) {
		return SearchResult{}, errors.New("invalid glob filter")
	}
	if opts.Glob != "" {
		if _, err := path.Match(opts.Glob, "sample.txt"); err != nil {
			return SearchResult{}, err
		}
	}
	limit := opts.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var re *regexp.Regexp
	if opts.Regex {
		var err error
		re, err = regexp.Compile(opts.Query)
		if err != nil {
			return SearchResult{}, err
		}
	}
	cleanDir, err := Clean(dir, false)
	if err != nil {
		return SearchResult{}, err
	}
	parentRoot, base, err := w.parent(cleanDir, false)
	if err != nil {
		return SearchResult{}, err
	}
	startRoot, err := openSubRoot(parentRoot, base)
	_ = parentRoot.Close()
	if err != nil {
		return SearchResult{}, err
	}

	rules := w.loadGitignore()
	result := SearchResult{Matches: []Match{}}

	workerCount := runtime.NumCPU()
	if workerCount < 2 {
		workerCount = 2
	}
	if workerCount > 8 {
		workerCount = 8
	}

	jobs := make(chan searchCandidate, 64)
	results := make(chan searchFileResult, 64)
	var stopWalk atomic.Bool
	var scannedFiles atomic.Int32

	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				if ctx.Err() != nil {
					job.sr.release()
					continue
				}
				f, info, err := regular(job.sr.root, job.base)
				if err != nil {
					job.sr.release()
					results <- searchFileResult{index: job.index}
					continue
				}
				if info.Size() > MaxFileBytes {
					_ = f.Close()
					job.sr.release()
					results <- searchFileResult{index: job.index}
					continue
				}
				b, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
				_ = f.Close()
				job.sr.release()
				if err != nil || len(b) > MaxFileBytes || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
					results <- searchFileResult{index: job.index}
					continue
				}
				scannedFiles.Add(1)
				var fileMatches []Match
				hitCap := false
				lineNo := 0
				rem := b
				for len(rem) > 0 {
					var lineBytes []byte
					if idx := bytes.IndexByte(rem, '\n'); idx >= 0 {
						lineBytes = rem[:idx]
						rem = rem[idx+1:]
					} else {
						lineBytes = rem
						rem = nil
					}
					lineNo++
					if len(lineBytes) > 0 && lineBytes[len(lineBytes)-1] == '\r' {
						lineBytes = lineBytes[:len(lineBytes)-1]
					}
					var matched bool
					if re != nil {
						matched = re.Match(lineBytes)
					} else {
						matched = bytes.Contains(lineBytes, []byte(opts.Query))
					}
					if matched {
						v := string(lineBytes)
						if len(v) > 1000 {
							runes := []rune(v)
							if len(runes) > 1000 {
								v = string(runes[:1000])
							}
						}
						fileMatches = append(fileMatches, Match{Path: job.relPath, Line: lineNo, Text: v})
						if len(fileMatches) >= limit {
							hitCap = true
							break
						}
					}
				}
				results <- searchFileResult{index: job.index, matches: fileMatches, hitCap: hitCap}
			}
		}()
	}

	collected := make(map[int]searchFileResult)
	collectDone := make(chan struct{})
	go func() {
		defer close(collectDone)
		nextExpected := 0
		contiguousMatches := 0
		for res := range results {
			if len(res.matches) > 0 || res.hitCap {
				collected[res.index] = res
			} else if res.index >= nextExpected {
				collected[res.index] = searchFileResult{index: res.index}
			}
			for {
				cur, ok := collected[nextExpected]
				if !ok {
					break
				}
				contiguousMatches += len(cur.matches)
				if len(cur.matches) == 0 && !cur.hitCap {
					delete(collected, nextExpected)
				}
				nextExpected++
				if contiguousMatches > limit || (cur.hitCap && contiguousMatches >= limit) {
					stopWalk.Store(true)
				}
			}
		}
	}()

	nextIndex := 0
	var walk func(*os.Root, string, int) error
	walk = func(dirRoot *os.Root, relDir string, depth int) error {
		sr := newSharedRoot(dirRoot)
		defer sr.release()
		if err := ctx.Err(); err != nil {
			return err
		}
		if stopWalk.Load() {
			result.Truncated = true
			return nil
		}
		if depth > 32 || nextIndex >= 5000 {
			result.Truncated = true
			return nil
		}
		d, err := dirRoot.OpenFile(".", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		entries, readErr := d.ReadDir(MaxEntries + 1)
		_ = d.Close()
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if len(entries) > MaxEntries {
			return fmt.Errorf("directory exceeds %d entries; select a smaller directory", MaxEntries)
		}
		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di
			}
			return entries[i].Name() < entries[j].Name()
		})
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if stopWalk.Load() {
				result.Truncated = true
				return nil
			}
			if nextIndex >= 5000 {
				result.Truncated = true
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			relPath := path.Join(relDir, name)
			if _, cleanErr := Clean(relPath, false); cleanErr != nil {
				continue
			}
			isDir := entry.IsDir()
			if isDir {
				switch name {
				case "node_modules", "vendor", ".cache", "dist", "build", ".venv", "venv", "__pycache__", ".next", "target", "coverage":
					continue
				}
				if matchGitignore(rules, relPath, name, true) {
					continue
				}
				subRoot, subErr := openSubRoot(dirRoot, name)
				if subErr != nil {
					continue
				}
				if walkErr := walk(subRoot, relPath, depth+1); walkErr != nil {
					return walkErr
				}
				continue
			}
			if matchGitignore(rules, relPath, name, false) {
				continue
			}
			if !matchSearchGlob(opts.Glob, relPath, name) {
				continue
			}
			inf, infErr := entry.Info()
			if infErr != nil || !inf.Mode().IsRegular() || inf.Size() > MaxFileBytes {
				continue
			}
			idx := nextIndex
			nextIndex++
			sr.acquire()
			select {
			case jobs <- searchCandidate{index: idx, relPath: relPath, base: name, sr: sr}:
			case <-ctx.Done():
				sr.release()
				return ctx.Err()
			}
		}
		return nil
	}

	walkErr := walk(startRoot, cleanDir, 0)
	close(jobs)
	wg.Wait()
	close(results)
	<-collectDone

	if walkErr != nil {
		return SearchResult{}, walkErr
	}
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	result.FilesScanned = int(scannedFiles.Load())

	indices := make([]int, 0, len(collected))
	for idx := range collected {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		res := collected[idx]
		if res.hitCap {
			result.Truncated = true
		}
		for _, m := range res.matches {
			if len(result.Matches) >= limit {
				result.Truncated = true
				break
			}
			result.Matches = append(result.Matches, m)
		}
		if len(result.Matches) >= limit {
			break
		}
	}
	return result, nil
}
