package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

// Настройки для первоначального суперадмина
var SuperAdminUsername = "admin"
var SuperAdminPassword = "IkaRoot2014!"

// Настройки приложения
var AppConfig = struct {
	DBHost             string
	DBPort             int
	PageSize           int
	SessionTimeout     int // в часах
	PasswordMinLength  int
	PasswordGenLength  int
	DefaultAvatarColor string
}{
	DBHost:             "localhost",
	DBPort:             9000,
	PageSize:           50, // Уменьшаем размер страницы для лучшего UX
	SessionTimeout:     24,
	PasswordMinLength:  8,
	PasswordGenLength:  12,
	DefaultAvatarColor: "#3498db",
}

// Генерация случайного пароля
func GenerateRandomPassword(length int) (string, error) {
	if length < 8 {
		// Минимальная длина пароля
		length = 8
	}
	
	// Создаем буфер для случайных байтов
	b := make([]byte, length)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	
	// Кодируем байты в base64 и обрезаем до нужной длины
	return base64.StdEncoding.EncodeToString(b)[:length], nil
}

// Генерация строки подключения к БД
func GetDBConnectionString() string {
	return fmt.Sprintf("tcp://%s:%d?debug=false", AppConfig.DBHost, AppConfig.DBPort)
}
