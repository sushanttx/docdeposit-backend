package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"docdeposit/db" // Import our local db package

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/joho/godotenv"
)

func main() {
	// 1. Load Env & Connect DB
	godotenv.Load()
	db.Connect()
	defer db.Pool.Close()

	// 2. Setup Router
	r := chi.NewRouter()
	r.Use(middleware.Logger)       // Log every request
	r.Use(middleware.Recoverer)    // Don't crash on panic

	// 3. Define Routes
	r.Post("/upload", uploadHandler)

	// 4. Start Server
	port := os.Getenv("PORT")
	fmt.Printf("🚀 Server running on http://localhost:%s\n", port)
	http.ListenAndServe(":"+port, r)
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	// Limit upload size to 10MB
	r.ParseMultipartForm(10 << 20)

	// 1. Get the file from the request
	file, handler, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Error retrieving file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	fmt.Printf("Uploading File: %+v\n", handler.Filename)
	fmt.Printf("File Size: %+v\n", handler.Size)

	// 2. Create 'uploads' folder if not exists
	uploadDir := "./uploads"
	if _, err := os.Stat(uploadDir); os.IsNotExist(err) {
		os.Mkdir(uploadDir, os.ModePerm)
	}

	// 3. Construct local storage path
	// We add a timestamp to the filename to avoid overwrites
	// In Prod (Phase 2), this part changes to S3 logic.
	storedFilename := fmt.Sprintf("%d-%s", time.Now().Unix(), handler.Filename)
	filePath := filepath.Join(uploadDir, storedFilename)

	// 4. Save File to Disk
	dst, err := os.Create(filePath)
	if err != nil {
		http.Error(w, "Error creating file on server", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, "Error saving file", http.StatusInternalServerError)
		return
	}

	// 5. Insert Record into Database
	query := `
		INSERT INTO documents (filename, content_type, file_size, storage_path, upload_status) 
		VALUES ($1, $2, $3, $4, 'UPLOADED') 
		RETURNING id`
	
	var docID string
	err = db.Pool.QueryRow(context.Background(), query, 
		handler.Filename, 
		handler.Header.Get("Content-Type"), 
		handler.Size, 
		filePath,
	).Scan(&docID)

	if err != nil {
		log.Printf("DB Error: %v", err)
		http.Error(w, "Database Insertion Failed", http.StatusInternalServerError)
		return
	}

	// 6. Respond
	w.WriteHeader(http.StatusCreated)
	w.Write([]byte(fmt.Sprintf("File uploaded successfully. Doc ID: %s", docID)))
}