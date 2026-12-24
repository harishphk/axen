package sources

import (
	"github.com/harishphk/axen/internal/utils"
	"context"
	"path/filepath"
	"strings"
)

type SourceType string

const (
	SourceTypeGit         SourceType = "git"
	SourceTypeLocal       SourceType = "local"
	SourceTypeUnsupported SourceType = "unsupported"
)

type FetchResult struct {
	LocalPath      string
	Ref            string
	Type           SourceType
	ResolvedSource string
}

func hasGitRemoteHelper(source string) bool {
	prefix := source
	if idx := strings.IndexByte(source, '/'); idx != -1 {
		prefix = source[:idx]
	}
	return strings.Contains(prefix, "::")
}

func isUnsafeGitURL(source string) bool {
	lower := strings.ToLower(strings.TrimSpace(source))
	return strings.HasPrefix(lower, "-") ||
		strings.HasPrefix(lower, "git://-") ||
		strings.HasPrefix(lower, "ssh://-") ||
		strings.HasPrefix(lower, "git@-") ||
		hasGitRemoteHelper(lower)
}

func DetectSourceType(source string) SourceType {
	lower := strings.ToLower(source)
	if isUnsafeGitURL(source) {
		return SourceTypeUnsupported
	}
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(lower, "git://") || strings.HasPrefix(lower, "git@") {
		return SourceTypeGit
	}
	if strings.HasSuffix(lower, ".git") && !strings.Contains(source, ":") {
		return SourceTypeGit
	}
	if strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") || filepath.IsAbs(source) {
		return SourceTypeLocal
	}
	return SourceTypeUnsupported
}

func IsGitHubShorthand(source string) bool {
	lower := strings.ToLower(source)
	if strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") ||
		strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(lower, "git://") ||
		strings.HasPrefix(lower, "git@") || strings.Contains(source, "::") || filepath.IsAbs(source) {
		return false
	}

	cleanSource := strings.TrimSuffix(source, "/")
	parts := strings.Split(cleanSource, "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.Contains(cleanSource, " ") {
		return true
	}

	return false
}

func FetchSource(ctx context.Context, source string, namespaceName string) (*FetchResult, error) {
	originalSource := source
	
	cleanSource := strings.TrimSuffix(source, "/")
	isShorthand := IsGitHubShorthand(cleanSource)
	if isShorthand {
		source = "https://github.com/" + cleanSource + ".git"
	}

	srcType := DetectSourceType(source)

	switch srcType {
	case SourceTypeGit:
		localPath, ref, err := FetchGit(ctx, source, namespaceName)
		if err != nil {
			if isShorthand {
				return nil, utils.NewSourceError("Failed to fetch shorthand from GitHub. If this is not a GitHub repository, please provide the full URL. Original error: "+err.Error(), originalSource)
			}
			return nil, err
		}
		return &FetchResult{LocalPath: localPath, Ref: ref, Type: SourceTypeGit, ResolvedSource: source}, nil
	case SourceTypeLocal:
		localPath, ref, err := FetchLocal(source)
		if err != nil {
			return nil, err
		}
		return &FetchResult{LocalPath: localPath, Ref: ref, Type: SourceTypeLocal, ResolvedSource: localPath}, nil
	case SourceTypeUnsupported:
		return nil, utils.NewSourceError("Invalid source format. For GitHub, use 'owner/repo' or a full URL. For local directories, use a path starting with './', '/', or '~/'.", originalSource)
	default:
		return nil, utils.NewSourceError("Unknown source type", source)
	}
}
