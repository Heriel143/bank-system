package auth

import (
	"net/http"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
)

// The PIN and trusted-phone API's JSON shapes.
type (
	signUpRequest struct {
		Email      string `json:"email"`
		PIN        string `json:"pin"`
		DeviceName string `json:"device_name"`
	}
	phoneStartRequest struct {
		Purpose       string `json:"purpose"` // trust_phone (the default) or reset_pin
		Name          string `json:"name"`
		AccountNumber string `json:"account_number"`
		Phone         string `json:"phone"`
	}
	challengeResponse struct {
		ChallengeID uuid.UUID `json:"challenge_id"`
		MaskedPhone string    `json:"masked_phone"`
		ExpiresAt   time.Time `json:"expires_at"`
		ResendAt    time.Time `json:"resend_at"`
	}
	phoneVerifyRequest struct {
		ChallengeID uuid.UUID `json:"challenge_id"`
		Code        string    `json:"code"`
	}
	phoneTokenResponse struct {
		PhoneToken string `json:"phone_token"`
	}
	phoneCompleteRequest struct {
		PhoneToken string `json:"phone_token"`
		PIN        string `json:"pin"`     // to trust a phone
		NewPIN     string `json:"new_pin"` // to reset the PIN
		DeviceName string `json:"device_name"`
	}
	// deviceLoginResponse is a token response, with the phone's credentials.
	deviceLoginResponse struct {
		tokenResponse
		DeviceID     uuid.UUID     `json:"device_id"`
		DeviceSecret string        `json:"device_secret"`
		User         *userResponse `json:"user,omitempty"`
	}
	pinLoginRequest struct {
		DeviceID     uuid.UUID `json:"device_id"`
		DeviceSecret string    `json:"device_secret"`
		PIN          string    `json:"pin"`
	}
	setPINRequest struct {
		CurrentPIN string `json:"current_pin"`
		PIN        string `json:"pin"`
	}
	deviceResponse struct {
		ID         uuid.UUID `json:"id"`
		Name       string    `json:"name"`
		CreatedAt  time.Time `json:"created_at"`
		LastUsedAt time.Time `json:"last_used_at"`
		Biometric  bool      `json:"biometric"`
	}
	confirmRequest struct {
		DeviceID        uuid.UUID `json:"device_id"`
		PIN             string    `json:"pin"`              // or
		BiometricSecret string    `json:"biometric_secret"` // after the fingerprint
		Password        string    `json:"password"`         // scripts, in development
	}
	confirmResponse struct {
		ConfirmToken string `json:"confirm_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	biometricRequest struct {
		PIN string `json:"pin"`
	}
	biometricResponse struct {
		BiometricSecret string `json:"biometric_secret"`
	}
	biometricLoginRequest struct {
		DeviceID        uuid.UUID `json:"device_id"`
		DeviceSecret    string    `json:"device_secret"`
		BiometricSecret string    `json:"biometric_secret"`
	}
)

// registerPhones adds the PIN and trusted-phone routes to mux.
func (h *Handler) registerPhones(mux *http.ServeMux) {
	mux.Handle("POST /v1/auth/signup", httpx.HandlerFunc(h.signUp))
	mux.Handle("POST /v1/auth/phone/start", httpx.HandlerFunc(h.phoneStart))
	mux.Handle("POST /v1/auth/phone/verify", httpx.HandlerFunc(h.phoneVerify))
	mux.Handle("POST /v1/auth/phone/complete", httpx.HandlerFunc(h.phoneComplete))
	mux.Handle("POST /v1/auth/pin-login", httpx.HandlerFunc(h.pinLogin))
	mux.Handle("PUT /v1/auth/pin", h.verifier.Require(httpx.HandlerFunc(h.setPIN)))
	mux.Handle("GET /v1/auth/devices", h.verifier.Require(httpx.HandlerFunc(h.devices)))
	mux.Handle("DELETE /v1/auth/devices/{id}", h.verifier.Require(httpx.HandlerFunc(h.forgetDevice)))
	mux.Handle("POST /v1/auth/devices/{id}/biometric", h.verifier.Require(httpx.HandlerFunc(h.enableBiometric)))
	mux.Handle("DELETE /v1/auth/devices/{id}/biometric", h.verifier.Require(httpx.HandlerFunc(h.disableBiometric)))
	mux.Handle("POST /v1/auth/biometric-login", httpx.HandlerFunc(h.biometricLogin))
	mux.Handle("POST /v1/auth/confirm", h.verifier.Require(httpx.HandlerFunc(h.confirm)))
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) error {
	var req confirmRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	userID, _ := authn.UserID(r.Context())
	var token string
	var err error
	switch {
	case req.BiometricSecret != "":
		token, err = h.svc.ConfirmBiometric(r.Context(), userID, req.DeviceID, req.BiometricSecret)
	case req.Password != "":
		token, err = h.svc.ConfirmPassword(r.Context(), userID, req.Password)
	default:
		token, err = h.svc.ConfirmPIN(r.Context(), userID, req.DeviceID, req.PIN)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, confirmResponse{ConfirmToken: token, ExpiresIn: int(ConfirmTTL.Seconds())})
	return nil
}

func (h *Handler) enableBiometric(w http.ResponseWriter, r *http.Request) error {
	var req biometricRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	userID, _ := authn.UserID(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrDeviceNotFound
	}
	secret, err := h.svc.EnableBiometric(r.Context(), userID, id, req.PIN)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, biometricResponse{BiometricSecret: secret})
	return nil
}

func (h *Handler) disableBiometric(w http.ResponseWriter, r *http.Request) error {
	userID, _ := authn.UserID(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrDeviceNotFound
	}
	if err := h.svc.DisableBiometric(r.Context(), userID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) biometricLogin(w http.ResponseWriter, r *http.Request) error {
	var req biometricLoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.BiometricLogin(r.Context(), req.DeviceID, req.DeviceSecret, req.BiometricSecret)
	if err != nil {
		return err
	}
	writeTokens(w, r, t)
	return nil
}

func (h *Handler) signUp(w http.ResponseWriter, r *http.Request) error {
	var req signUpRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	u, login, err := h.svc.SignUp(r.Context(), req.Email, req.PIN, req.DeviceName)
	if err != nil {
		return err
	}
	user := toUserResponse(u)
	writeDeviceLogin(w, r, http.StatusCreated, login, &user)
	return nil
}

func (h *Handler) phoneStart(w http.ResponseWriter, r *http.Request) error {
	var req phoneStartRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	if req.Purpose == "" {
		req.Purpose = PurposeTrustPhone
	}
	c, err := h.svc.StartPhone(r.Context(), req.Purpose, req.Name, req.AccountNumber, req.Phone)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, r, http.StatusCreated, challengeResponse{
		ChallengeID: c.ID, MaskedPhone: c.MaskedPhone, ExpiresAt: c.ExpiresAt, ResendAt: c.ResendAt,
	})
	return nil
}

func (h *Handler) phoneVerify(w http.ResponseWriter, r *http.Request) error {
	var req phoneVerifyRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	token, err := h.svc.VerifyPhone(r.Context(), req.ChallengeID, req.Code)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, phoneTokenResponse{PhoneToken: token})
	return nil
}

func (h *Handler) phoneComplete(w http.ResponseWriter, r *http.Request) error {
	var req phoneCompleteRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	login, err := h.svc.CompletePhone(r.Context(), req.PhoneToken, req.PIN, req.NewPIN, req.DeviceName)
	if err != nil {
		return err
	}
	writeDeviceLogin(w, r, http.StatusOK, login, nil)
	return nil
}

func (h *Handler) pinLogin(w http.ResponseWriter, r *http.Request) error {
	var req pinLoginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	t, err := h.svc.PINLogin(r.Context(), req.DeviceID, req.DeviceSecret, req.PIN)
	if err != nil {
		return err
	}
	writeTokens(w, r, t)
	return nil
}

func (h *Handler) setPIN(w http.ResponseWriter, r *http.Request) error {
	var req setPINRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	id, _ := authn.UserID(r.Context())
	if err := h.svc.SetPIN(r.Context(), id, req.CurrentPIN, req.PIN); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) devices(w http.ResponseWriter, r *http.Request) error {
	id, _ := authn.UserID(r.Context())
	ds, err := h.svc.Devices(r.Context(), id)
	if err != nil {
		return err
	}
	out := make([]deviceResponse, len(ds))
	for i, d := range ds {
		out[i] = deviceResponse{ID: d.ID, Name: d.Name, CreatedAt: d.CreatedAt, LastUsedAt: d.LastUsedAt, Biometric: d.Biometric}
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"devices": out})
	return nil
}

func (h *Handler) forgetDevice(w http.ResponseWriter, r *http.Request) error {
	userID, _ := authn.UserID(r.Context())
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrDeviceNotFound
	}
	if err := h.svc.ForgetDevice(r.Context(), userID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// writeDeviceLogin sends a new trusted phone's credentials, and its session.
func writeDeviceLogin(w http.ResponseWriter, r *http.Request, status int, l DeviceLogin, u *userResponse) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, status, deviceLoginResponse{
		tokenResponse: tokenResponse{
			AccessToken:  l.Tokens.Access,
			TokenType:    "Bearer",
			ExpiresIn:    int(l.Tokens.ExpiresIn.Seconds()),
			RefreshToken: l.Tokens.Refresh,
		},
		DeviceID:     l.DeviceID,
		DeviceSecret: l.Secret,
		User:         u,
	})
}
