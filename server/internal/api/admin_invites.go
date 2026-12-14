package api

import (
	"net/http"
	"strconv"

	"github.com/riba2534/passkey-box/server/internal/store"
)

type inviteView struct {
	ID        int64  `json:"id"`
	Prefix    string `json:"prefix"`
	MaxUses   int    `json:"max_uses"`
	UsedCount int    `json:"used_count"`
	CreatedAt string `json:"created_at"`
}

func newInviteView(i store.Invite) inviteView {
	return inviteView{
		ID:        i.ID,
		Prefix:    i.Prefix,
		MaxUses:   i.MaxUses,
		UsedCount: i.UsedCount,
		CreatedAt: formatTime(i.CreatedAt),
	}
}

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request, _ *caller) {
	invites, err := s.opts.Store.ListInvites(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	views := make([]inviteView, 0, len(invites))
	for _, i := range invites {
		views = append(views, newInviteView(i))
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": views})
}

func (s *Server) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request, c *caller) {
	var req struct {
		MaxUses int `json:"max_uses"`
	}
	if !s.registrationEnabled(w) || !readJSON(w, r, &req) {
		return
	}
	invite, code, err := s.opts.Store.CreateInvite(r.Context(), c.actor(), req.MaxUses, s.opts.Now())
	if err != nil {
		s.writeStoreError(w, err, inviteNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": newInviteView(invite), "code": code})
}

func inviteNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "invitation not found")
}

func (s *Server) handleAdminDeleteInvite(w http.ResponseWriter, r *http.Request, c *caller) {
	id, err := strconv.ParseInt(r.PathValue("invite_id"), 10, 64)
	if err != nil {
		inviteNotFound(w)
		return
	}
	s.writeNoContent(w, s.opts.Store.DeleteInvite(r.Context(), c.actor(), id, s.opts.Now()), inviteNotFound)
}
