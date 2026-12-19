package httpapi

import (
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/lDizil/promocode-checker/farm/internal/domain"
)

const (
	defaultJobsLimit = 50
	maxJobsLimit     = 200
)

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.JobFilter{
		MerchantSlug: strings.TrimSpace(q.Get("merchant_slug")),
		Status:       strings.TrimSpace(q.Get("status")),
		Outcome:      strings.TrimSpace(q.Get("outcome")),
		Limit:        defaultJobsLimit,
		Offset:       0,
	}
	if filter.Status != "" && !domain.IsValidJobStatus(filter.Status) {
		s.writeDomainError(w, r, domain.InvalidInput("invalid status filter"))
		return
	}
	if filter.Outcome != "" && !domain.IsValidOutcome(filter.Outcome) {
		s.writeDomainError(w, r, domain.InvalidInput("invalid outcome filter"))
		return
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		limit, err := strconv.Atoi(rawLimit)
		if err != nil || limit < 1 || limit > maxJobsLimit {
			s.writeDomainError(w, r, domain.InvalidInput("limit must be between 1 and %d", maxJobsLimit))
			return
		}
		filter.Limit = limit
	}
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		offset, err := strconv.Atoi(rawOffset)
		if err != nil || offset < 0 {
			s.writeDomainError(w, r, domain.InvalidInput("offset must be >= 0"))
			return
		}
		filter.Offset = offset
	}

	page, err := s.store.ListJobs(r.Context(), filter)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleGetJobDebug(w http.ResponseWriter, r *http.Request) {
	jobID, err := parseUUIDParam(r.PathValue("job_id"), "job_id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	debug, err := s.store.GetJobDebug(r.Context(), jobID)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, debug)
}

func (s *Server) handleGetJobArtifact(w http.ResponseWriter, r *http.Request) {
	jobID, err := parseUUIDParam(r.PathValue("job_id"), "job_id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	artifactID, err := parseUUIDParam(r.PathValue("artifact_id"), "artifact_id")
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}

	art, err := s.store.GetJobArtifact(r.Context(), jobID, artifactID)
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}

	contentType, forceAttachment := safeArtifactContentType(art.ContentType)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if forceAttachment {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(art.Data)
}

func safeArtifactContentType(raw string) (string, bool) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(raw))
	if err != nil {
		return "application/octet-stream", true
	}
	switch strings.ToLower(mediaType) {
	case "image/png", "image/jpeg", "image/webp":
		return strings.ToLower(mediaType), false
	case "text/plain":
		return "text/plain; charset=utf-8", false
	case "application/json":
		return "application/json; charset=utf-8", false
	case "application/xml", "text/xml":
		return "text/plain; charset=utf-8", false
	case "text/html":
		return "text/plain; charset=utf-8", true
	default:
		return "application/octet-stream", true
	}
}
