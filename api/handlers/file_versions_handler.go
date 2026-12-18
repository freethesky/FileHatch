package handlers

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// versionedWrite serializes writes to realPath, preserves its current content
// as a version and then runs write. If write fails, the snapshot is rolled
// back; if the snapshot fails, write is not run and the current file is kept.
func versionedWrite(dataRoot, realPath, actor string, write func() error) error {
	unlock := LockCompletionPath(filepath.Clean(realPath))
	defer unlock()
	rollback, err := fileVersionStoreFor(dataRoot).snapshotLocked(realPath, actor)
	if err != nil {
		return err
	}
	if err := write(); err != nil {
		rollback()
		return err
	}
	// Tell the SMB watcher capture that this change came from the API.
	MarkVersionSelfWrite(realPath)
	return nil
}

// snapshotBeforeOverwrite preserves realPath when the caller already holds
// LockCompletionPath(realPath) (tus upload completion).
func snapshotBeforeOverwrite(dataRoot, realPath, actor string) (func(), error) {
	return fileVersionStoreFor(dataRoot).snapshotLocked(realPath, actor)
}

// FileVersionResponse is one item of GET /api/file-versions.
type FileVersionResponse struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
}

// RestoreFileVersionRequest is the body of POST /api/file-versions/restore.
type RestoreFileVersionRequest struct {
	Path string `json:"path"`
	ID   string `json:"id"`
}

// resolveVersionTarget maps a virtual path to a local real path and enforces
// read (or write) permission. Returns realPath == "" with a nil error when the
// storage has no local file (non-local external storage); callers then use
// result.Backend/result.RelPath (S3 versions, see file_versions_s3.go).
func (h *Handler) resolveVersionTarget(virtualPath string, claims *JWTClaims, write bool) (string, *ResolveResult, *APIError) {
	if claims == nil {
		return "", nil, ErrUnauthorized("")
	}
	if strings.TrimSpace(virtualPath) == "" {
		return "", nil, ErrMissingParameter("path")
	}
	if !strings.HasPrefix(virtualPath, "/") {
		virtualPath = "/" + virtualPath
	}
	if _, err := validateAndCleanPath(virtualPath); err != nil {
		return "", nil, ErrInvalidPath(err.Error())
	}

	result, realPath, err := h.resolveStorageForOperation(virtualPath, claims)
	if err != nil {
		return "", nil, ErrInvalidPath(err.Error())
	}
	if write {
		if err := checkReadonly(result); err != nil {
			return "", nil, ErrForbidden(err.Error())
		}
	}

	switch {
	case result.StorageType == StorageExternal && realPath == "":
		return "", result, nil
	case result.StorageType == StorageShared:
		allowed := h.CanReadSharedDrive(claims.UserID, virtualPath)
		if write {
			allowed = h.CanWriteSharedDrive(claims.UserID, virtualPath)
		}
		if !allowed {
			return "", nil, ErrForbidden("No permission for this file")
		}
	case realPath == "" || result.StorageType == StorageSharedWithMe:
		allowed := h.CanReadSharedFile(claims.UserID, virtualPath)
		if write {
			allowed = h.CanWriteSharedFile(claims.UserID, virtualPath)
		}
		if !allowed {
			return "", nil, ErrForbidden("No permission for this file")
		}
		sharedRealPath, _, err := h.GetSharedFileOwnerPath(claims.UserID, virtualPath)
		if err != nil {
			return "", nil, ErrNotFound("File")
		}
		realPath = sharedRealPath
	}
	return realPath, result, nil
}

// ListFileVersions returns the stored previous versions of a file.
// @Summary		List file versions
// @Tags		Files
// @Produce		json
// @Param		path	query		string	true	"Virtual file path"
// @Success		200		{object}	map[string]interface{}	"{versions:[{id,createdAt,size}]}"
// @Security	BearerAuth
// @Router		/file-versions [get]
func (h *Handler) ListFileVersions(c echo.Context) error {
	claims, _ := c.Get("user").(*JWTClaims)
	realPath, result, apiErr := h.resolveVersionTarget(c.QueryParam("path"), claims, false)
	if apiErr != nil {
		return RespondError(c, apiErr)
	}
	out := []FileVersionResponse{}
	if realPath == "" && result != nil && result.StorageType == StorageExternal {
		if sb := s3VersionBackend(result.Backend); sb != nil {
			versions, err := sb.ListVersions(c.Request().Context(), result.RelPath)
			if err != nil {
				if errors.Is(err, errS3ReservedPath) {
					return RespondError(c, ErrInvalidPath(err.Error()))
				}
				return RespondError(c, ErrOperationFailed("list file versions", err))
			}
			out = versions
		}
	}
	if realPath != "" {
		versions, err := fileVersionStoreFor(h.dataRoot).List(realPath)
		if err != nil {
			return RespondError(c, ErrOperationFailed("list file versions", err))
		}
		for _, v := range versions {
			out = append(out, FileVersionResponse{ID: v.ID, CreatedAt: v.CreatedAt, Size: v.Size})
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"versions": out})
}

// RestoreFileVersion replaces the current file with a stored version. The
// current content is preserved as a new version first.
// @Summary		Restore file version
// @Tags		Files
// @Accept		json
// @Produce		json
// @Param		body	body		RestoreFileVersionRequest	true	"{path,id}"
// @Success		200		{object}	map[string]interface{}	"Restored"
// @Security	BearerAuth
// @Router		/file-versions/restore [post]
func (h *Handler) RestoreFileVersion(c echo.Context) error {
	claims, _ := c.Get("user").(*JWTClaims)
	var req RestoreFileVersionRequest
	if err := c.Bind(&req); err != nil {
		return RespondError(c, ErrBadRequest("Invalid request body"))
	}
	if strings.TrimSpace(req.ID) == "" {
		return RespondError(c, ErrMissingParameter("id"))
	}
	realPath, result, apiErr := h.resolveVersionTarget(req.Path, claims, true)
	if apiErr != nil {
		return RespondError(c, apiErr)
	}
	var s3Backend *S3Backend
	if realPath == "" && result != nil && result.StorageType == StorageExternal {
		s3Backend = s3VersionBackend(result.Backend)
	}
	if realPath == "" && s3Backend == nil {
		return RespondError(c, ErrBadRequest("File versions are not supported for this storage"))
	}
	if s3Backend != nil && !validS3VersionID(req.ID) {
		return RespondError(c, ErrBadRequest("Invalid version id"))
	}
	if result != nil {
		if lockErr := h.CheckFileLockForOperation(result.DisplayPath, claims.UserID); lockErr != nil {
			return RespondError(c, lockErr)
		}
	}

	if s3Backend != nil {
		err := s3Backend.RestoreVersion(c.Request().Context(), result.RelPath, req.ID)
		invalidateCachedPath(result.Backend, result.RelPath)
		if err != nil {
			if errors.Is(err, ErrFileVersionNotFound) {
				return RespondError(c, ErrNotFound("File version"))
			}
			if errors.Is(err, errS3ReservedPath) {
				return RespondError(c, ErrInvalidPath(err.Error()))
			}
			s3VersionCounters.restoreFailures.Add(1)
			return RespondError(c, ErrOperationFailed("restore file version", err))
		}
		s3VersionCounters.restores.Add(1)
	} else {
		if err := fileVersionStoreFor(h.dataRoot).Restore(realPath, req.ID, claims.Username); err != nil {
			if errors.Is(err, ErrFileVersionNotFound) {
				return RespondError(c, ErrNotFound("File version"))
			}
			fileVersionCounters.restoreFailures.Add(1)
			return RespondError(c, ErrOperationFailed("restore file version", err))
		}
		fileVersionCounters.restores.Add(1)
	}

	virtualPath := req.Path
	if !strings.HasPrefix(virtualPath, "/") {
		virtualPath = "/" + virtualPath
	}
	if h.auditHandler != nil {
		_ = h.auditHandler.LogEvent(&claims.UserID, c.RealIP(), EventFileEdit, virtualPath, map[string]any{
			"source":    "version-restore",
			"versionId": req.ID,
		})
	}
	BroadcastFileChange(FileChangeEvent{
		Type:      "write",
		Path:      virtualPath,
		Name:      filepath.Base(virtualPath),
		Timestamp: time.Now().Unix(),
	})
	return c.JSON(http.StatusOK, map[string]any{"success": true, "path": virtualPath, "id": req.ID})
}

// StartFileVersionRetention runs the retention/GC pass at the given interval
// until ctx is cancelled. Optional: the coordinator wires it in main.go.
// It covers the local store and, when FILE_VERSIONS_S3_ENABLED is on, every
// active S3 external storage. The S3 pass assumes a single API instance per
// bucket/prefix (no distributed lock).
func (h *Handler) StartFileVersionRetention(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	store := fileVersionStoreFor(h.dataRoot)
	localEnabled := store != nil && store.cfg.Enabled
	s3Enabled := loadS3VersionConfigFromEnv().Enabled
	if !localEnabled && !s3Enabled {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if localEnabled {
					if err := store.RunRetention(now); err != nil {
						fileVersionCounters.pruneFailures.Add(1)
						LogError("File version retention failed", err)
					}
				}
				if s3Enabled {
					if err := h.runS3VersionRetention(ctx, now); err != nil {
						LogError("S3 file version retention failed", err)
					}
				}
			}
		}
	}()
}
