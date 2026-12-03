package main

import (
	"log"
	"net/http"
	"os"

	"online-voting/internal/handler"
	"online-voting/internal/storage"
)

func main() {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "voting.db"
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	store, err := storage.NewSQLiteStore(dbPath)
	if err != nil {
		log.Fatalf("ошибка инициализации БД: %v", err)
	}
	defer store.Close()

	mux := http.NewServeMux()
	apiHandler := handler.NewPollHandler(store)
	apiHandler.RegisterRoutes(mux)

	// Раздача статических файлов клиентского веб-интерфейса
	fileServer := http.FileServer(http.Dir("web"))
	mux.Handle("/", fileServer)

	addr := ":" + port
	log.Printf("Сервер «Онлайн-голосование» запущен на http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("ошибка работы HTTP-сервера: %v", err)
	}
}
