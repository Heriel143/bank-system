package notification

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/notification/notificationdb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Inbox page sizes.
const (
	DefaultInboxPage = 20
	MaxInboxPage     = 100
)

// An InboxItem is one note in a customer's inbox.
type InboxItem struct {
	ID     uuid.UUID
	Note   Note
	At     time.Time
	ReadAt *time.Time
}

// An InboxPage is a page of a customer's inbox, newest first.
type InboxPage struct {
	Items      []InboxItem
	NextCursor string // "" on the last page
}

// Inbox returns a page of userID's inbox: every kind, or one of KindMoney,
// KindLoans and KindSecurity.
func (s *Store) Inbox(ctx context.Context, userID uuid.UUID, kind, cursor string, limit int) (InboxPage, error) {
	if limit == 0 {
		limit = DefaultInboxPage
	}
	var v apperr.ValidationError
	if limit < 1 || limit > MaxInboxPage {
		v.Add("limit", fmt.Sprintf("must be between 1 and %d", MaxInboxPage))
	}
	if kind != "" && kind != KindMoney && kind != KindLoans && kind != KindSecurity {
		v.Add("kind", "must be money, loans or security")
	}
	afterAt, afterID, err := decodeInboxCursor(cursor)
	if err != nil {
		v.Add("cursor", "invalid cursor")
	}
	if err := v.Err(); err != nil {
		return InboxPage{}, err
	}
	p := notificationdb.ListInboxParams{UserID: userID, PageSize: int32(limit + 1)}
	if kind != "" {
		p.Kind = pgtype.Text{String: kind, Valid: true}
	}
	if afterID != nil {
		p.AfterAt = pgtype.Timestamptz{Time: afterAt, Valid: true}
		p.AfterID = afterID
	}
	rows, err := s.q.ListInbox(ctx, p)
	if err != nil {
		return InboxPage{}, fmt.Errorf("list inbox: %w", err)
	}
	var out InboxPage
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		out.NextCursor = encodeInboxCursor(last.SentAt, last.EventID)
	}
	out.Items = make([]InboxItem, len(rows))
	for i, r := range rows {
		item := InboxItem{ID: r.EventID, At: r.SentAt, Note: Note{
			Kind: r.Kind.String, Title: r.Title, Body: r.Body, TitleSw: r.TitleSw, BodySw: r.BodySw, Link: r.Link,
		}}
		if r.ReadAt.Valid {
			at := r.ReadAt.Time
			item.ReadAt = &at
		}
		out.Items[i] = item
	}
	return out, nil
}

// Unread counts the notes userID hasn't read.
func (s *Store) Unread(ctx context.Context, userID uuid.UUID) (int64, error) {
	n, err := s.q.CountUnread(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("count unread: %w", err)
	}
	return n, nil
}

// MarkRead marks some of userID's notes read, or every one when ids is nil.
// Somebody else's IDs are ignored.
func (s *Store) MarkRead(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (int64, error) {
	n, err := s.q.MarkRead(ctx, notificationdb.MarkReadParams{UserID: userID, Ids: ids})
	if err != nil {
		return 0, fmt.Errorf("mark read: %w", err)
	}
	return n, nil
}

// An inbox cursor is the last row's time and ID, opaque to clients.
func encodeInboxCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "." + id.String()))
}

func decodeInboxCursor(cursor string) (time.Time, *uuid.UUID, error) {
	if cursor == "" {
		return time.Time{}, nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, nil, err
	}
	micros, rest, ok := strings.Cut(string(b), ".")
	if !ok {
		return time.Time{}, nil, fmt.Errorf("no ID")
	}
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return time.Time{}, nil, err
	}
	id, err := uuid.Parse(rest)
	if err != nil {
		return time.Time{}, nil, err
	}
	return time.UnixMicro(n), &id, nil
}
