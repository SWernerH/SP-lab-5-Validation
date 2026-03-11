package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type envelope map[string]any

type application struct{}

func (app *application) writeJSON(w http.ResponseWriter, status int, data envelope, headers http.Header) error {

	js, err := json.Marshal(data)
	if err != nil {
		return err
	}

	js = append(js, '\n')

	// FIX: safely handle nil headers
	for key, values := range headers {
		for _, v := range values {
			w.Header().Add(key, v)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	_, err = w.Write(js)
	return err
}

func (app *application) readJSON(w http.ResponseWriter, r *http.Request, dst any) error {

	const maxBytes = 1_048_576

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	dec := json.NewDecoder(r.Body)

	// FIX: prevents unknown JSON fields
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)

	if err != nil {

		var syntaxError *json.SyntaxError
		var unmarshalTypeError *json.UnmarshalTypeError
		var invalidUnmarshalError *json.InvalidUnmarshalError
		var maxBytesError *http.MaxBytesError

		switch {

		case errors.As(err, &syntaxError):
			return fmt.Errorf("body contains badly-formed JSON (at character %d)", syntaxError.Offset)

		case errors.Is(err, io.ErrUnexpectedEOF):
			return errors.New("body contains badly-formed JSON")

		case errors.As(err, &unmarshalTypeError):

			if unmarshalTypeError.Field != "" {
				return fmt.Errorf("body contains incorrect JSON type for field %q", unmarshalTypeError.Field)
			}

			return fmt.Errorf("body contains incorrect JSON type")

		case errors.Is(err, io.EOF):

			// FIX: empty body detection
			return errors.New("body must not be empty")

		case strings.Contains(err.Error(), "unknown field"):

			fieldName := strings.TrimPrefix(err.Error(), "json: unknown field ")
			return fmt.Errorf("body contains unknown key %s", fieldName)

		case errors.As(err, &maxBytesError):

			return fmt.Errorf("body must not be larger than %d bytes", maxBytesError.Limit)

		case errors.As(err, &invalidUnmarshalError):

			panic(err)

		default:
			return err
		}
	}

	// FIX: prevent multiple JSON objects
	err = dec.Decode(&struct{}{})

	if !errors.Is(err, io.EOF) {
		return errors.New("body must only contain a single JSON value")
	}

	return nil
}

type Student struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Programme string `json:"programme"`
	Year      int    `json:"year"`
}

type Course struct {
	Code        string   `json:"code"`
	Title       string   `json:"title"`
	Credits     int      `json:"credits"`
	Enrolled    int      `json:"enrolled"`
	Instructors []string `json:"instructors"`
}

var students = []Student{
	{1, "Eve Castillo", "BSc Computer Science", 2},
	{2, "Marco Tillett", "BSc Computer Science", 3},
	{3, "Aisha Gentle", "BSc Information Systems", 1},
	{4, "Raj Palacio", "BSc Computer Science", 4},
}

var courses = []Course{
	{
		Code:        "CMPS2212",
		Title:       "GUI Programming",
		Credits:     3,
		Enrolled:    28,
		Instructors: []string{"Boss"},
	},
	{
		Code:        "CMPS3412",
		Title:       "Database Systems",
		Credits:     3,
		Enrolled:    22,
		Instructors: []string{"Dr. Ramos"},
	},
}

func (app *application) listStudents(w http.ResponseWriter, r *http.Request) {

	err := app.writeJSON(w, http.StatusOK, envelope{"students": students}, nil)

	if err != nil {
		app.serverError(w, err)
	}
}

func (app *application) getStudent(w http.ResponseWriter, r *http.Request) {

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)

	//FIX: reject invalid or negative IDs
	if err != nil || id < 1 {
		app.notFound(w)
		return
	}

	for _, s := range students {

		if s.ID == id {

			extra := http.Header{
				"X-Resource-Id": []string{strconv.FormatInt(id, 10)},
			}

			err := app.writeJSON(w, http.StatusOK, envelope{"student": s}, extra)

			if err != nil {
				app.serverError(w, err)
			}

			return
		}
	}

	app.notFound(w)
}

func (app *application) createStudent(w http.ResponseWriter, r *http.Request) {

	var input struct {
		Name      string `json:"name"`
		Programme string `json:"programme"`
		Year      int    `json:"year"`
	}

	err := app.readJSON(w, r, &input)

	if err != nil {
		app.badRequest(w, err.Error())
		return
	}

	// FIX: remove whitespace before validation
	input.Name = strings.TrimSpace(input.Name)
	input.Programme = strings.TrimSpace(input.Programme)

	v := newValidator()

	v.Check(input.Name != "", "name", "must be provided")
	v.Check(len(input.Name) <= 100, "name", "must not exceed 100 characters")

	v.Check(input.Programme != "", "programme", "must be provided")

	v.Check(between(input.Year, 1, 4), "year", "must be between 1 and 4")

	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	newStudent := Student{
		ID:        int64(len(students) + 1),
		Name:      input.Name,
		Programme: input.Programme,
		Year:      input.Year,
	}

	extra := http.Header{
		"Location": []string{"/students/" + strconv.FormatInt(newStudent.ID, 10)},
	}

	err = app.writeJSON(w, http.StatusCreated, envelope{"student": newStudent}, extra)

	if err != nil {
		app.serverError(w, err)
	}
}

func (app *application) updateStudent(w http.ResponseWriter, r *http.Request) {

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)

	if err != nil || id < 1 {
		app.notFound(w)
		return
	}

	var input struct {
		Name      string `json:"name"`
		Programme string `json:"programme"`
		Year      int    `json:"year"`
	}

	err = app.readJSON(w, r, &input)

	if err != nil {
		app.badRequest(w, err.Error())
		return
	}

	// FIX: remove whitespace before validation
	input.Name = strings.TrimSpace(input.Name)
	input.Programme = strings.TrimSpace(input.Programme)

	v := newValidator()

	v.Check(input.Name != "", "name", "must be provided")
	v.Check(len(input.Name) <= 100, "name", "must not exceed 100 characters")

	v.Check(input.Programme != "", "programme", "must be provided")

	v.Check(between(input.Year, 1, 4), "year", "must be between 1 and 4")

	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	for _, s := range students {

		if s.ID == id {

			updated := Student{
				ID:        id,
				Name:      input.Name,
				Programme: input.Programme,
				Year:      input.Year,
			}

			err := app.writeJSON(w, http.StatusOK, envelope{"student": updated}, nil)

			if err != nil {
				app.serverError(w, err)
			}

			return
		}
	}

	app.notFound(w)
}

func (app *application) listCourses(w http.ResponseWriter, r *http.Request) {

	err := app.writeJSON(w, http.StatusOK, envelope{"courses": courses}, nil)

	if err != nil {
		app.serverError(w, err)
	}
}

func (app *application) health(w http.ResponseWriter, r *http.Request) {

	extra := http.Header{
		"Cache-Control": []string{"public, max-age=30"},
	}

	err := app.writeJSON(w, http.StatusOK, envelope{
		"status":    "available",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}, extra)

	if err != nil {
		app.serverError(w, err)
	}
}

func (app *application) echoHeaders(w http.ResponseWriter, r *http.Request) {

	received := make(map[string]string)

	for name, values := range r.Header {
		received[name] = strings.Join(values, ", ")
	}

	extra := http.Header{
		"X-Total-Headers": []string{strconv.Itoa(len(received))},
	}

	err := app.writeJSON(w, http.StatusOK, envelope{
		"headers_received": received,
		"count":            len(received),
	}, extra)

	if err != nil {
		app.serverError(w, err)
	}
}

func (app *application) serverError(w http.ResponseWriter, err error) {
	log.Println(err)

	app.writeJSON(w, http.StatusInternalServerError, envelope{
		"error": "the server encountered a problem",
	}, nil)
}

func (app *application) notFound(w http.ResponseWriter) {

	app.writeJSON(w, http.StatusNotFound, envelope{
		"error": "the requested resource could not be found",
	}, nil)
}

func (app *application) badRequest(w http.ResponseWriter, msg string) {

	app.writeJSON(w, http.StatusBadRequest, envelope{
		"error": msg,
	}, nil)
}

func (app *application) failedValidation(w http.ResponseWriter, errors map[string]string) {

	app.writeJSON(w, http.StatusUnprocessableEntity, envelope{
		"errors": errors,
	}, nil)
}

func main() {

	app := &application{}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /students", app.listStudents)
	mux.HandleFunc("GET /students/{id}", app.getStudent)
	mux.HandleFunc("POST /students", app.createStudent)
	mux.HandleFunc("PUT /students/{id}", app.updateStudent)

	mux.HandleFunc("GET /courses", app.listCourses)
	mux.HandleFunc("GET /health", app.health)
	mux.HandleFunc("GET /headers", app.echoHeaders)

	log.Println("Starting server on :4000")

	err := http.ListenAndServe(":4000", mux)

	log.Fatal(err)
}