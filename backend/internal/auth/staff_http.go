package auth

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// The staff API's JSON shapes.
type (
	changePasswordRequest struct {
		Email           string `json:"email"`
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	newStaffRequest struct {
		Email    string     `json:"email"`
		FullName string     `json:"full_name"`
		Roles    []string   `json:"roles"`
		BranchID *uuid.UUID `json:"branch_id"`
	}
	// updateStaffRequest tells a missing branch_id, which leaves the branch
	// alone, from "branch_id": null, which moves them to head office.
	updateStaffRequest struct {
		Roles    []string        `json:"roles"`
		BranchID json.RawMessage `json:"branch_id"`
		Status   string          `json:"status"`
	}
	// A temporary password is shown once, to the admin who made it.
	temporaryPasswordResponse struct {
		Staff             *Staff `json:"staff,omitempty"`
		TemporaryPassword string `json:"temporary_password"`
	}
	staffListResponse struct {
		Staff []Staff `json:"staff"`
	}
	// A name in the directory: who made or approved something, for any
	// member of staff to read. Nothing else about them.
	directoryEntry struct {
		ID       uuid.UUID `json:"id"`
		FullName string    `json:"full_name"`
	}
	directoryResponse struct {
		Staff []directoryEntry `json:"staff"`
	}
)

// registerStaff adds the staff routes. Signing in and changing a password
// need no token; everything else needs a staff token, and managing staff
// needs the admin role.
func (h *Handler) registerStaff(mux *http.ServeMux) {
	mux.Handle("POST /v1/staff/auth/login", httpx.HandlerFunc(h.staffLogin))
	mux.Handle("POST /v1/staff/auth/refresh", httpx.HandlerFunc(h.staffRefresh))
	mux.Handle("POST /v1/staff/auth/logout", httpx.HandlerFunc(h.staffLogout))
	mux.Handle("POST /v1/staff/auth/password", httpx.HandlerFunc(h.changeStaffPassword))
	mux.Handle("GET /v1/staff/auth/me", h.staffVerifier.Require(httpx.HandlerFunc(h.staffMe)))
	mux.Handle("GET /v1/staff/directory", h.staffVerifier.Require(httpx.HandlerFunc(h.staffDirectory)))

	admin := func(f httpx.HandlerFunc) http.Handler {
		return httpx.Chain(f, h.staffVerifier.Require, authn.RequireRole(RoleAdmin))
	}
	mux.Handle("GET /v1/staff/users", admin(h.listStaff))
	mux.Handle("POST /v1/staff/users", admin(h.createStaff))
	mux.Handle("GET /v1/staff/users/{id}", admin(h.getStaff))
	mux.Handle("PATCH /v1/staff/users/{id}", admin(h.updateStaff))
	mux.Handle("POST /v1/staff/users/{id}/reset-password", admin(h.resetStaffPassword))
}

func (h *Handler) staffLogin(w http.ResponseWriter, r *http.Request) error {
	var req credentials
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.StaffLogin(r.Context(), req.Email, req.Password)
	if err != nil {
		return err
	}
	writeTokens(w, r, t)
	return nil
}

func (h *Handler) staffRefresh(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.StaffRefresh(r.Context(), req.RefreshToken)
	if err != nil {
		return err
	}
	writeTokens(w, r, t)
	return nil
}

func (h *Handler) staffLogout(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := h.svc.StaffLogout(r.Context(), req.RefreshToken); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) changeStaffPassword(w http.ResponseWriter, r *http.Request) error {
	var req changePasswordRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := h.svc.ChangeStaffPassword(r.Context(), req.Email, req.CurrentPassword, req.NewPassword); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) staffMe(w http.ResponseWriter, r *http.Request) error {
	id, _ := authn.UserID(r.Context())
	st, err := h.svc.GetStaff(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, st)
	return nil
}

// staffDirectory names every member of staff, disabled ones too: they may
// have made a cash movement or a KYC decision that someone still reads.
func (h *Handler) staffDirectory(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.ListStaff(r.Context())
	if err != nil {
		return err
	}
	entries := make([]directoryEntry, len(list))
	for i, st := range list {
		entries[i] = directoryEntry{ID: st.ID, FullName: st.FullName}
	}
	httpx.WriteJSON(w, r, http.StatusOK, directoryResponse{Staff: entries})
	return nil
}

func (h *Handler) listStaff(w http.ResponseWriter, r *http.Request) error {
	list, err := h.svc.ListStaff(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, staffListResponse{Staff: list})
	return nil
}

func (h *Handler) createStaff(w http.ResponseWriter, r *http.Request) error {
	var req newStaffRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	actor, _ := authn.UserID(r.Context())
	st, temporary, err := h.svc.CreateStaff(r.Context(), actor, NewStaff{
		Email: req.Email, FullName: req.FullName, Roles: req.Roles, BranchID: req.BranchID,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", "/v1/staff/users/"+st.ID.String())
	httpx.WriteJSON(w, r, http.StatusCreated, temporaryPasswordResponse{Staff: &st, TemporaryPassword: temporary})
	return nil
}

func (h *Handler) getStaff(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrStaffNotFound
	}
	st, err := h.svc.GetStaff(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, st)
	return nil
}

func (h *Handler) updateStaff(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrStaffNotFound
	}
	var req updateStaffRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	u := StaffUpdate{Roles: req.Roles, Status: req.Status}
	if req.BranchID != nil {
		u.SetBranch = true
		if !bytes.Equal(req.BranchID, []byte("null")) {
			var branch uuid.UUID
			if err := json.Unmarshal(req.BranchID, &branch); err != nil {
				return httpx.NewError(http.StatusBadRequest, "bad_request", "branch_id must be a UUID or null")
			}
			u.BranchID = &branch
		}
	}
	actor, _ := authn.UserID(r.Context())
	st, err := h.svc.UpdateStaff(r.Context(), actor, id, u)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusOK, st)
	return nil
}

func (h *Handler) resetStaffPassword(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrStaffNotFound
	}
	actor, _ := authn.UserID(r.Context())
	temporary, err := h.svc.ResetStaffPassword(r.Context(), actor, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, temporaryPasswordResponse{TemporaryPassword: temporary})
	return nil
}
