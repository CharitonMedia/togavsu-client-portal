package portal

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// History brings over what clients had in the portal a firm used before: their
// conversations with the real dates, authors and read marks, and the day each shared
// document reached them. Only an admin may send it. It writes nothing a person would
// be told about: no email, no notification, no timeline row, and it never changes who
// may see a document. Every record names its old id, so sending the same history again
// adds nothing.

// History is the body of POST /api/history.
type History struct {
	Threads   []HistoryThread   `json:"threads"`
	Documents []HistoryDocument `json:"documents"`
}

// HistoryThread is one old conversation with one client on one matter.
type HistoryThread struct {
	SourceID  string           `json:"source_id"`
	MatterID  string           `json:"matter_id"`
	ContactID string           `json:"contact_id"`
	Subject   string           `json:"subject"`
	Status    string           `json:"status"`
	CreatedAt time.Time        `json:"created_at"`
	Messages  []HistoryMessage `json:"messages"`
}

// HistoryMessage is one old message. Author is client, for the thread's own client, or
// staff, with the user who wrote it.
type HistoryMessage struct {
	SourceID     string     `json:"source_id"`
	Author       string     `json:"author"`
	AuthorUserID string     `json:"author_user_id"`
	Body         string     `json:"body"`
	CreatedAt    time.Time  `json:"created_at"`
	ReadAt       *time.Time `json:"read_at"`
	FileIDs      []string   `json:"file_ids"`
}

// HistoryDocument is the day a document on a matter reached the client, whether the
// client sent it, and which clients have opened it.
type HistoryDocument struct {
	FileID     string        `json:"file_id"`
	AddedAt    time.Time     `json:"added_at"`
	FromClient bool          `json:"from_client"`
	ViewedBy   []HistoryView `json:"viewed_by"`
}

// HistoryView is a client's first look at a document.
type HistoryView struct {
	ContactID string    `json:"contact_id"`
	At        time.Time `json:"at"`
}

// HistoryAdded counts what one call added.
type HistoryAdded struct {
	Threads   int `json:"threads"`
	Messages  int `json:"messages"`
	Documents int `json:"documents"`
	Views     int `json:"views"`
}

func (s *Server) apiHistory(w http.ResponseWriter, r *http.Request, v *viewer) {
	if !v.has("admin") {
		writeJSONError(w, &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "Only an admin can bring over portal history."})
		return
	}
	var in History
	if e := decodeJSON(r, &in); e != nil {
		writeJSONError(w, e)
		return
	}
	out, err := s.importHistory(r.Context(), v, in)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// past refuses a missing or future time, and one before the time it must follow.
func (s *Server) past(what string, at, after time.Time) error {
	if at.IsZero() || at.After(s.c.Now()) || at.Before(after) {
		return badRequest("Give " + what + " its real time, not later than now.")
	}
	return nil
}

// historyClient is the portal user of a client contact on the matter.
func (s *Server) historyClient(ctx context.Context, v *viewer, matter, contact string) (string, error) {
	if !validID(contact) {
		return "", badRequest("Choose a client on the matter.")
	}
	ps, err := s.clientParties(ctx, v, matter)
	if err != nil {
		return "", err
	}
	party := false
	for _, p := range ps {
		party = party || p.ContactID == contact
	}
	if !party {
		return "", badRequest("That contact isn't a client on this matter.")
	}
	var acc ClientAccess
	err = s.api.Get(ctx, v.Token, "/api/v1/client-access?contact_id="+contact, &acc)
	if coreapi.IsNotFound(err) {
		return "", badRequest("This client has no portal sign-in yet. Make it first, then send their history.")
	}
	return acc.UserID, err
}

// historyFile is a live file on the matter, or on any matter when matter is empty.
func (s *Server) historyFile(ctx context.Context, v *viewer, matter, id string) (File, error) {
	f, err := s.file(ctx, v, id)
	if coreapi.IsNotFound(err) || err == nil && (f.MatterID == nil || f.TrashedAt != nil || matter != "" && !f.OnMatter(matter)) {
		return File{}, badRequest("A document in this history isn't on the matter: " + id)
	}
	return f, err
}

// importHistory checks everything first, then writes it in one transaction.
func (s *Server) importHistory(ctx context.Context, v *viewer, in History) (HistoryAdded, error) {
	var out HistoryAdded
	clients := make([]string, len(in.Threads))
	var staff []string
	for i := range in.Threads {
		t := &in.Threads[i]
		if t.SourceID == "" || len(t.Messages) == zero {
			return out, badRequest("Each conversation needs its source_id and at least one message.")
		}
		if utf8.RuneCountInString(t.Subject) > maxSubjectChars {
			return out, badRequest("The subject is longer than 200 characters.")
		}
		switch t.Status {
		case "":
			t.Status = "active"
		case "active", "archived", "closed":
		default:
			return out, badRequest("status is active, archived or closed.")
		}
		if err := s.past("each conversation", t.CreatedAt, time.Time{}); err != nil {
			return out, err
		}
		if _, err := s.matter(ctx, v, t.MatterID); err != nil {
			return out, err
		}
		user, err := s.historyClient(ctx, v, t.MatterID, t.ContactID)
		if err != nil {
			return out, err
		}
		clients[i] = user
		for j := range t.Messages {
			m := &t.Messages[j]
			if m.SourceID == "" || strings.TrimSpace(m.Body) == "" {
				return out, badRequest("Each message needs its source_id and its text.")
			}
			switch m.Author {
			case "client":
				m.AuthorUserID = user
			case "staff":
				if !validID(m.AuthorUserID) || m.AuthorUserID == user {
					return out, badRequest("A staff message needs the firm user who wrote it.")
				}
				staff = append(staff, m.AuthorUserID)
			default:
				return out, badRequest("author is client or staff.")
			}
			if err := s.past("each message", m.CreatedAt, time.Time{}); err != nil {
				return out, err
			}
			if m.ReadAt != nil {
				if err := s.past("each read mark", *m.ReadAt, m.CreatedAt); err != nil {
					return out, err
				}
			}
			for _, id := range m.FileIDs {
				if _, err := s.historyFile(ctx, v, t.MatterID, id); err != nil {
					return out, err
				}
			}
		}
	}
	names := s.staffNames(ctx, v, staff)
	for _, id := range staff {
		if _, ok := names[id]; !ok {
			return out, badRequest("A staff message needs the firm user who wrote it.")
		}
	}
	type view struct {
		user string
		at   int64
	}
	views := make([][]view, len(in.Documents))
	for i, d := range in.Documents {
		f, err := s.historyFile(ctx, v, "", d.FileID)
		if err != nil {
			return out, err
		}
		if err := s.past("each document", d.AddedAt, time.Time{}); err != nil {
			return out, err
		}
		for _, vw := range d.ViewedBy {
			if err := s.past("each view", vw.At, time.Time{}); err != nil {
				return out, err
			}
			user, err := s.historyClient(ctx, v, *f.MatterID, vw.ContactID)
			if err != nil {
				return out, err
			}
			views[i] = append(views[i], view{user, vw.At.Unix()})
		}
	}

	tx, err := s.c.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	for i, t := range in.Threads {
		if err := s.addHistoryThread(ctx, tx, clients[i], t, &out); err != nil {
			return HistoryAdded{}, err
		}
	}
	now := s.now()
	for i, d := range in.Documents {
		n, err := affected(tx.ExecContext(ctx, `INSERT INTO document_history (file_id, added_at, from_client, created_at) VALUES ($1, $2, $3, $4)
  ON CONFLICT (file_id) DO NOTHING`, d.FileID, d.AddedAt.Unix(), d.FromClient, now))
		if err != nil {
			return HistoryAdded{}, err
		}
		out.Documents += n
		for _, vw := range views[i] {
			n, err := affected(tx.ExecContext(ctx, `INSERT INTO file_views (file_id, user_id, first_viewed_at, last_viewed_at) VALUES ($1, $2, $3, $3)
  ON CONFLICT (file_id, user_id) DO NOTHING`, d.FileID, vw.user, vw.at))
			if err != nil {
				return HistoryAdded{}, err
			}
			out.Views += n
		}
	}
	if err := tx.Commit(); err != nil {
		return HistoryAdded{}, err
	}
	return out, nil
}

func affected(res sql.Result, err error) (int, error) {
	if err != nil {
		return zero, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// claimSource ties an old record to a new id. When the old record is already here it
// answers the id it has.
func (s *Server) claimSource(ctx context.Context, tx *sql.Tx, kind, source string) (id string, added bool, err error) {
	id = newID(s.c.Now())
	n, err := affected(tx.ExecContext(ctx, `INSERT INTO history_sources (kind, source_id, record_id, created_at) VALUES ($1, $2, $3, $4)
  ON CONFLICT (kind, source_id) DO NOTHING`, kind, source, id, s.now()))
	if err != nil || n > zero {
		return id, err == nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT record_id FROM history_sources WHERE kind = $1 AND source_id = $2`, kind, source).Scan(&id)
	return id, false, err
}

func (s *Server) addHistoryThread(ctx context.Context, tx *sql.Tx, client string, t HistoryThread, out *HistoryAdded) error {
	id, added, err := s.claimSource(ctx, tx, "thread", t.SourceID)
	if err != nil {
		return err
	}
	started := t.CreatedAt.Unix()
	if added {
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_threads (`+threadCols+`, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $7)`,
			id, t.MatterID, t.ContactID, strings.TrimSpace(t.Subject), t.Messages[zero].AuthorUserID, t.Status, started); err != nil {
			return err
		}
		out.Threads++
	} else {
		// The same old conversation must still be this client's on this matter.
		var matter, contact string
		err := tx.QueryRowContext(ctx, `SELECT matter_id, contact_id FROM message_threads WHERE id = $1`, id).Scan(&matter, &contact)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if matter != t.MatterID || contact != t.ContactID {
			return conflict("Conversation " + t.SourceID + " was already brought over for another client or matter.")
		}
	}
	for _, m := range t.Messages {
		msg, added, err := s.claimSource(ctx, tx, "message", m.SourceID)
		if err != nil {
			return err
		}
		if !added {
			continue
		}
		var read any
		if m.ReadAt != nil {
			read = m.ReadAt.Unix()
		}
		at := m.CreatedAt.Unix()
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (id, thread_id, author_user_id, author_kind, body, read_at, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`,
			msg, id, m.AuthorUserID, m.Author, m.Body, read, at); err != nil {
			return err
		}
		for _, f := range m.FileIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_attachments (message_id, file_id, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, msg, f, at); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE message_threads SET last_message_at = GREATEST(last_message_at, $1), updated_at = GREATEST(updated_at, $1) WHERE id = $2`, at, id); err != nil {
			return err
		}
		out.Messages++
	}
	return nil
}

// documentPast is what document_history holds for a file.
type documentPast struct {
	added      time.Time
	fromClient bool
}

// documentHistory reads the brought-over days of a matter's documents, by file. The
// ids come from the core's own list for the viewer.
func (s *Server) documentHistory(ctx context.Context, fs []File) (map[string]documentPast, error) {
	ids := make([]string, zero, len(fs))
	for _, f := range fs {
		ids = append(ids, f.ID)
	}
	out := map[string]documentPast{}
	if len(ids) == zero {
		return out, nil
	}
	rows, err := s.c.DB.QueryContext(ctx, `SELECT file_id, added_at, from_client FROM document_history WHERE file_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at int64
		var p documentPast
		if err := rows.Scan(&id, &at, &p.fromClient); err != nil {
			return nil, err
		}
		p.added = time.Unix(at, int64(zero)).UTC()
		out[id] = p
	}
	return out, rows.Err()
}
