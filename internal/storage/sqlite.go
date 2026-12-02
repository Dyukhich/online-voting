package storage

import (
	"database/sql"
	"errors"
	"math"

	"online-voting/internal/model"
	_ "modernc.org/sqlite"
)

var (
	ErrPollNotFound = errors.New("опрос не найден")
)

// PollStore определяет интерфейс хранилища опросов и голосов.
type PollStore interface {
	ListPolls() ([]model.PollSummary, error)
	GetPoll(id int64) (*model.PollDetail, error)
	GetResults(id int64) (*model.PollResults, error)
	CreatePoll(req model.CreatePollRequest) (*model.PollDetail, error)
	CastVote(pollID, optionID int64) (*model.PollResults, error)
	Close() error
}

// SQLiteStore реализует PollStore на базе встраиваемой СУБД SQLite3.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore открывает БД, включает внешние ключи, создаёт таблицы и добавляет начальные опросы.
func NewSQLiteStore(dsn string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec("PRAGMA foreign_keys = ON;"); err != nil {
		db.Close()
		return nil, err
	}

	store := &SQLiteStore{db: db}
	if err := store.initSchema(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.seedIfEmpty(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) initSchema() error {
	const schema = `
	CREATE TABLE IF NOT EXISTS polls (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		question    TEXT     NOT NULL,
		description TEXT     NOT NULL DEFAULT '',
		created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS options (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		poll_id     INTEGER NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
		text        TEXT    NOT NULL,
		votes_count INTEGER NOT NULL DEFAULT 0
	);`
	_, err := s.db.Exec(schema)
	return err
}

func (s *SQLiteStore) seedIfEmpty() error {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM polls").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	type seedOption struct {
		text  string
		votes int
	}
	seeds := []struct {
		question    string
		description string
		options     []seedOption
	}{
		{
			question:    "Какой язык программирования вам больше нравится?",
			description: "Учебный опрос среди студентов кафедры вычислительной техники.",
			options: []seedOption{
				{text: "C++", votes: 8},
				{text: "Python", votes: 12},
				{text: "Java", votes: 4},
				{text: "C#", votes: 6},
			},
		},
		{
			question:    "Какой формат консультации перед экзаменом удобнее?",
			description: "Голосование учебной группы ЗКИ22-07Б по формату предэкзаменационной встречи.",
			options: []seedOption{
				{text: "Очно в аудитории ИКИТ", votes: 5},
				{text: "Онлайн в Discord / Telegram", votes: 9},
				{text: "Запись видеоразбора типовых задач", votes: 4},
			},
		},
		{
			question:    "Какую СУБД выбрать для учебного клиент-серверного проекта?",
			description: "Техническое голосование проектной команды.",
			options: []seedOption{
				{text: "SQLite3", votes: 7},
				{text: "PostgreSQL", votes: 6},
				{text: "MySQL", votes: 2},
			},
		},
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, p := range seeds {
		res, err := tx.Exec("INSERT INTO polls (question, description) VALUES (?, ?)", p.question, p.description)
		if err != nil {
			return err
		}
		pollID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, opt := range p.options {
			if _, err := tx.Exec(
				"INSERT INTO options (poll_id, text, votes_count) VALUES (?, ?, ?)",
				pollID, opt.text, opt.votes,
			); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

func (s *SQLiteStore) ListPolls() ([]model.PollSummary, error) {
	const q = `
	SELECT
		p.id,
		p.question,
		p.description,
		COUNT(o.id) AS options_count,
		COALESCE(SUM(o.votes_count), 0) AS total_votes
	FROM polls p
	LEFT JOIN options o ON o.poll_id = p.id
	GROUP BY p.id
	ORDER BY p.id ASC;`

	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.PollSummary, 0)
	for rows.Next() {
		var item model.PollSummary
		if err := rows.Scan(&item.ID, &item.Question, &item.Description, &item.OptionsCount, &item.TotalVotes); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func (s *SQLiteStore) GetPoll(id int64) (*model.PollDetail, error) {
	var detail model.PollDetail
	err := s.db.QueryRow("SELECT id, question, description FROM polls WHERE id = ?", id).
		Scan(&detail.ID, &detail.Question, &detail.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPollNotFound
	}
	if err != nil {
		return nil, err
	}

	opts, total, err := s.loadOptions(id)
	if err != nil {
		return nil, err
	}
	detail.Options = opts
	detail.TotalVotes = total
	return &detail, nil
}

func (s *SQLiteStore) GetResults(id int64) (*model.PollResults, error) {
	var res model.PollResults
	err := s.db.QueryRow("SELECT id, question FROM polls WHERE id = ?", id).
		Scan(&res.PollID, &res.Question)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPollNotFound
	}
	if err != nil {
		return nil, err
	}

	opts, total, err := s.loadOptions(id)
	if err != nil {
		return nil, err
	}
	res.Options = opts
	res.TotalVotes = total
	return &res, nil
}

func (s *SQLiteStore) CreatePoll(req model.CreatePollRequest) (*model.PollDetail, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec("INSERT INTO polls (question, description) VALUES (?, ?)", req.Question, req.Description)
	if err != nil {
		return nil, err
	}
	pollID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	for _, optText := range req.Options {
		if _, err := tx.Exec("INSERT INTO options (poll_id, text, votes_count) VALUES (?, ?, 0)", pollID, optText); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetPoll(pollID)
}

func (s *SQLiteStore) CastVote(pollID, optionID int64) (*model.PollResults, error) {
	var exists int
	if err := s.db.QueryRow("SELECT 1 FROM polls WHERE id = ?", pollID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPollNotFound
	} else if err != nil {
		return nil, err
	}

	if _, err := s.db.Exec("UPDATE options SET votes_count = votes_count + 1 WHERE id = ?", optionID); err != nil {
		return nil, err
	}
	return s.GetResults(pollID)
}

func (s *SQLiteStore) loadOptions(pollID int64) ([]model.Option, int, error) {
	rows, err := s.db.Query("SELECT id, poll_id, text, votes_count FROM options WHERE poll_id = ? ORDER BY id ASC", pollID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	opts := make([]model.Option, 0)
	total := 0
	for rows.Next() {
		var opt model.Option
		if err := rows.Scan(&opt.ID, &opt.PollID, &opt.Text, &opt.VotesCount); err != nil {
			return nil, 0, err
		}
		total += opt.VotesCount
		opts = append(opts, opt)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	for i := range opts {
		pct := (float64(opts[i].VotesCount) / float64(total)) * 100.0
		opts[i].Percentage = math.Round(pct*10) / 10
	}
	return opts, total, nil
}
