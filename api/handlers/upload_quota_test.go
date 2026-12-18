package handlers

import (
	"errors"
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	tusd "github.com/tus/tusd/v2/pkg/handler"
)

func TestUploadRejectsUnavailablePersonalQuota(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT COALESCE").WithArgs(DefaultUserQuota, "tester").
		WillReturnError(errors.New("database unavailable"))

	handler := UploadHandler{db: db, dataRoot: t.TempDir()}
	var event tusd.HookEvent
	event.HTTPRequest.Header = make(http.Header)
	event.HTTPRequest.Header.Set(TrustedUploadUsernameHeader, "tester")
	event.HTTPRequest.Header.Set(TrustedUploadUserIDHeader, "1")
	event.Upload.Size = 10
	event.Upload.MetaData = map[string]string{"path": "/home", "filename": "hello.txt"}
	response, _, err := handler.preUploadCreateCallback(event)
	if err == nil || response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected rejection with HTTP 503, got %d, %v", response.StatusCode, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedDriveQuotaRejectsLookupFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT storage_quota, storage_used FROM shared_folders").
		WithArgs("team").WillReturnError(errors.New("database unavailable"))
	handler := UploadHandler{db: db}
	allowed, _, _, err := handler.checkSharedDriveQuota("/shared/team", 10)
	if allowed || err == nil {
		t.Fatalf("expected quota lookup failure, got allowed=%v, err=%v", allowed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
