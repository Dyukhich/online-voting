package storage

import (
	"errors"
	"path/filepath"
	"testing"

	"online-voting/internal/model"
)

func TestNewSQLiteStore_InitAndSeedIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "voting_test.db")

	store1, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("ошибка создания хранилища: %v", err)
	}

	polls, err := store1.ListPolls()
	if err != nil {
		_ = store1.Close()
		t.Fatalf("ошибка ListPolls: %v", err)
	}
	if len(polls) != 3 {
		_ = store1.Close()
		t.Fatalf("ожидалось 3 предзаполненных опроса, получено %d", len(polls))
	}
	if polls[0].OptionsCount != 4 || polls[0].TotalVotes != 30 {
		_ = store1.Close()
		t.Errorf("для контрольного опроса ожидалось 4 варианта и 30 голосов, получено %d и %d",
			polls[0].OptionsCount, polls[0].TotalVotes)
	}
	if err := store1.Close(); err != nil {
		t.Fatalf("ошибка закрытия БД: %v", err)
	}

	// Повторное открытие того же файла не должно дублировать начальные опросы
	store2, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("ошибка повторного открытия хранилища: %v", err)
	}
	defer func() { _ = store2.Close() }()

	pollsAfter, err := store2.ListPolls()
	if err != nil {
		t.Fatalf("ошибка ListPolls после переоткрытия: %v", err)
	}
	if len(pollsAfter) != 3 {
		t.Fatalf("после повторного запуска число опросов не должно расти: ожидалось 3, получено %d", len(pollsAfter))
	}
}

func TestSQLiteStore_GetPollAndVoterStatus(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("ошибка создания БД в памяти: %v", err)
	}
	defer func() { _ = store.Close() }()

	detail, err := store.GetPoll(1, "voter-1")
	if err != nil {
		t.Fatalf("ошибка GetPoll(1): %v", err)
	}
	if len(detail.Options) != 4 || detail.HasVoted || detail.VotedOptionID != nil {
		t.Errorf("некорректное состояние до голосования: len=%d, hasVoted=%v, votedOpt=%v",
			len(detail.Options), detail.HasVoted, detail.VotedOptionID)
	}

	// Отдаём голос и проверяем обновление флага HasVoted и VotedOptionID
	if _, err := store.CastVote(1, 2, "voter-1"); err != nil {
		t.Fatalf("ошибка CastVote: %v", err)
	}

	detailAfter, err := store.GetPoll(1, "voter-1")
	if err != nil {
		t.Fatalf("ошибка GetPoll после голосования: %v", err)
	}
	if !detailAfter.HasVoted || detailAfter.VotedOptionID == nil || *detailAfter.VotedOptionID != 2 {
		t.Errorf("ожидалось has_voted=true и voted_option_id=2, получено: has_voted=%v, id=%v",
			detailAfter.HasVoted, detailAfter.VotedOptionID)
	}

	if _, err := store.GetPoll(999, "voter-1"); !errors.Is(err, ErrPollNotFound) {
		t.Fatalf("для несуществующего опроса ожидалась ErrPollNotFound, получено: %v", err)
	}
}

func TestSQLiteStore_CreatePollAndZeroVotes(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("ошибка создания БД в памяти: %v", err)
	}
	defer func() { _ = store.Close() }()

	created, err := store.CreatePoll(model.CreatePollRequest{
		Question:    "Какой редактор кода используете?",
		Description: "Опрос группы ЗКИ22-07Б",
		Options:     []string{"VS Code", "GoLand"},
	})
	if err != nil {
		t.Fatalf("ошибка CreatePoll: %v", err)
	}
	if created.ID <= 0 || len(created.Options) != 2 || created.TotalVotes != 0 {
		t.Fatalf("некорректный созданный опрос: %+v", created)
	}

	results, err := store.GetResults(created.ID)
	if err != nil {
		t.Fatalf("ошибка GetResults нового опроса: %v", err)
	}
	for _, opt := range results.Options {
		if opt.Percentage != 0.0 {
			t.Errorf("при 0 голосов ожидалось 0.0%%, получено %.1f%%", opt.Percentage)
		}
	}
}

func TestSQLiteStore_CastVoteErrorsAndAtomicity(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("ошибка создания БД в памяти: %v", err)
	}
	defer func() { _ = store.Close() }()

	if _, err := store.CastVote(999, 1, "u1"); !errors.Is(err, ErrPollNotFound) {
		t.Fatalf("ожидалась ErrPollNotFound, получено: %v", err)
	}

	// Вариант 5 принадлежит второму опросу, а не первому
	if _, err := store.CastVote(1, 5, "u1"); !errors.Is(err, ErrOptionNotFound) {
		t.Fatalf("ожидалась ErrOptionNotFound для чужого варианта, получено: %v", err)
	}

	// Первый голос успешен
	res1, err := store.CastVote(1, 1, "u-dup")
	if err != nil {
		t.Fatalf("первый голос должен пройти без ошибки: %v", err)
	}
	if res1.TotalVotes != 31 {
		t.Fatalf("ожидалось 31 голос, получено %d", res1.TotalVotes)
	}

	// Повторный голос того же пользователя должен откатить транзакцию и вернуть ErrAlreadyVoted
	if _, err := store.CastVote(1, 2, "u-dup"); !errors.Is(err, ErrAlreadyVoted) {
		t.Fatalf("ожидалась ErrAlreadyVoted при повторном голосе, получено: %v", err)
	}

	resAfter, err := store.GetResults(1)
	if err != nil {
		t.Fatalf("ошибка GetResults: %v", err)
	}
	if resAfter.TotalVotes != 31 {
		t.Errorf("после отклонённого повторного голоса сумма не должна измениться: ожидалось 31, получено %d", resAfter.TotalVotes)
	}
}

func TestSQLiteStore_GetResultsAndNotFound(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("ошибка создания БД в памяти: %v", err)
	}
	defer func() { _ = store.Close() }()

	res, err := store.GetResults(1)
	if err != nil {
		t.Fatalf("ошибка GetResults(1): %v", err)
	}
	if res.TotalVotes != 30 || res.Options[1].Text != "Python" || res.Options[1].Percentage != 40.0 {
		t.Errorf("некорректные результаты контрольного опроса: %+v", res)
	}

	if _, err := store.GetResults(999); !errors.Is(err, ErrPollNotFound) {
		t.Fatalf("ожидалась ErrPollNotFound, получено: %v", err)
	}
}
