package handler

import (
	"database/sql"
	"net/http"

	"github.com/labstack/echo/v4"
)

func AddMajor(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		name := c.FormValue("name")
		_, err := db.Exec("INSERT INTO majors (name) VALUES (?)", name)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Jurusan berhasil ditambahkan"})
	}
}

func UpdateMajor(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id := c.Param("id")
		name := c.FormValue("name")
		_, err := db.Exec("UPDATE majors SET name=? WHERE id=?", name, id)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Jurusan berhasil diperbarui"})
	}
}

func GetMajorsJSON(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		rows, err := db.Query("SELECT id, COALESCE(name, '') FROM majors ORDER BY name ASC")
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		defer rows.Close()

		type MajorInfo struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		}
		majors := make([]MajorInfo, 0)
		for rows.Next() {
			var m MajorInfo
			if err := rows.Scan(&m.ID, &m.Name); err == nil {
				majors = append(majors, m)
			}
		}
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status": "success",
			"data":   majors,
		})
	}
}

func DeleteMajor(db *sql.DB) echo.HandlerFunc {
	return func(c echo.Context) error {
		id := c.Param("id")
		_, err := db.Exec("DELETE FROM majors WHERE id=?", id)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"message": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "success", "message": "Jurusan dihapus"})
	}
}
