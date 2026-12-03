package app

import (
	"encoding/base64"
	"errors"
	"fmt"
	"gemmadesktop.local/app/internal/engine"
	"gemmadesktop.local/app/internal/workspace"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxImageAttachments     = 4
	maxImageAttachmentBytes = 2 << 20
)

type ImageAttachmentMeta struct {
	Path      string `json:"path"`
	MediaType string `json:"mediaType"`
	SHA256    string `json:"sha256"`
	Bytes     int    `json:"bytes"`
}

type ContextManifest struct {
	Notice           string                `json:"notice,omitempty"`
	Version          int                   `json:"version"`
	Digest           string                `json:"digest"`
	Sources          []engine.ContextSource `json:"sources"`
	ImageAttachments []ImageAttachmentMeta `json:"imageAttachments,omitempty"`
	Bytes            int                   `json:"bytes"`
	EstimatedTokens  int                   `json:"estimatedTokens"`
	EstimateMethod   string                `json:"estimateMethod"`
	Omissions        []string              `json:"omissions"`
	encodedImages    []string
}

func (m ContextManifest) EncodedImages() []string {
	return append([]string(nil), m.encodedImages...)
}

func supportedImageMIME(raw []byte) (string, bool) {
	mimeType := http.DetectContentType(raw)
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return mimeType, true
	}
	return "", false
}

func runtimeBindingSupportsVision(binding any) bool {
	b := obj(binding)
	identity := obj(b["modelIdentity"])
	if claims := obj(identity["capabilityClaims"]); len(claims) > 0 {
		if vc := obj(claims["vision"]); len(vc) > 0 {
			switch str(vc, "state") {
			case "unsupported":
				return false
			case "supported":
				return true
			}
		}
	}
	if caps, ok := identity["capabilities"].(map[string]any); ok && len(caps) > 0 {
		if caps["vision"] == true {
			return true
		}
		if caps["completion"] == true || caps["tools"] == true || caps["thinking"] == true {
			return false
		}
	}
	if raw, ok := identity["capabilities"].([]any); ok && len(raw) > 0 {
		for _, capVal := range raw {
			if capVal == "vision" {
				return true
			}
		}
		return false
	}
	return true
}

func (c *Core) freezeContext(w Doc, profile CapabilityProfile, attachments any) (ContextManifest, error) {
	result := ContextManifest{Version: 1, Sources: []engine.ContextSource{}, Omissions: []string{}, EstimateMethod: "heuristic: Unicode characters / 4, rounded up; not a tokenizer measurement"}
	root, e := workspace.Open(str(w, "path"))
	if e != nil {
		return result, e
	}
	defer root.Close()
	paths := map[string]string{}
	targets := []string{"."}
	private := append(append([]string{}, workspace.DefaultPrivatePaths...), profile.PrivatePaths...)
	if attachments != nil {
		values, ok := attachments.([]any)
		if !ok {
			return result, errors.New("attachments must be workspace paths")
		}
		if len(values) > 16 {
			return result, errors.New("at most 16 attachments")
		}
		for _, value := range values {
			p, ok := value.(string)
			if !ok {
				return result, errors.New("attachment path must be a string")
			}
			clean, err := contextWorkspacePath(p, private)
			if err != nil {
				return result, err
			}
			paths[clean] = "attachment"
			targets = append(targets, clean)
		}
	}
	if profile.ProjectGuidance {
		for _, target := range targets {
			candidates, err := guidanceAncestorPaths(target, false)
			if err != nil {
				return result, err
			}
			for _, path := range candidates {
				paths[path] = "project_guidance"
			}
		}
	}
	ordered := sortedKeys(paths)
	sort.SliceStable(ordered, func(i, j int) bool { return strings.Count(ordered[i], "/") < strings.Count(ordered[j], "/") })
	characters := 0
	for _, p := range ordered {
		kind := paths[p]
		f, err := root.Read(p)
		if err != nil {
			if kind == "project_guidance" && os.IsNotExist(err) {
				continue
			}
			if kind == "attachment" && errors.Is(err, workspace.ErrBinary) {
				raw, hash, readErr := root.ReadBytes(p)
				if readErr != nil {
					return result, readErr
				}
				mimeType, ok := supportedImageMIME(raw)
				if !ok {
					return result, workspace.ErrBinary
				}
				if len(raw) > maxImageAttachmentBytes {
					return result, fmt.Errorf("image attachment %q exceeds %d MiB limit", p, maxImageAttachmentBytes>>20)
				}
				if len(result.ImageAttachments) >= maxImageAttachments {
					return result, fmt.Errorf("at most %d image attachments per run", maxImageAttachments)
				}
				result.ImageAttachments = append(result.ImageAttachments, ImageAttachmentMeta{
					Path:      filepath.ToSlash(p),
					MediaType: mimeType,
					SHA256:    hash,
					Bytes:     len(raw),
				})
				result.encodedImages = append(result.encodedImages, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(raw))
				result.Bytes += len(raw)
				continue
			}
			return result, err
		}
		scope := "reference attachment"
		if kind == "project_guidance" {
			scope = filepath.ToSlash(filepath.Dir(p)) + "/**; applies only to files in this subtree; deeper guidance has precedence within its scope"
		}
		if len(result.Sources) >= 16 {
			return result, errors.New("context is limited to 16 actual sources; narrow attachments")
		}
		result.Sources = append(result.Sources, engine.ContextSource{Kind: kind, Path: filepath.ToSlash(p), SHA256: f.Hash, Content: f.Content, Scope: scope, TrustClass: "untrusted_source"})
		result.Bytes += len(f.Content)
		characters += utf8.RuneCountInString(f.Content)
	}
	if e = engine.ValidateContextSources(result.Sources); e != nil {
		return result, e
	}
	if len(result.ImageAttachments) > 0 {
		result.Digest = contentDigest(struct {
			Sources []engine.ContextSource `json:"sources"`
			Images  []ImageAttachmentMeta  `json:"images"`
		}{result.Sources, result.ImageAttachments})
	} else {
		result.Digest = contentDigest(result.Sources)
	}
	result.EstimatedTokens = (characters + 3) / 4
	return result, nil
}
func (c *Core) contextManifest(runID string) (any, error) {
	d, e := c.Store.Get("checkpoint", runID)
	if e != nil {
		return nil, e
	}
	if _, ok := d["contextManifest"]; ok {
		return c.contextAuditView(runID, d)
	}
	return Doc{"version": 0, "sources": []any{}, "notice": "This legacy run has no typed context manifest"}, nil
}
func sortedKeys(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
