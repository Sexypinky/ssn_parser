package main

import (
    "database/sql"
    "fmt"
    "io/ioutil"
    "net/http"
    "strings"
    "time"
    "github.com/google/uuid"
)


// SystemSetting представляет настройку системы
type SystemSetting struct {
    Key         string
    Value       string
    Description string
    UpdatedAt   time.Time
    UpdatedBy   string
}

// ActivityLog представляет запись в журнале действий
type ActivityLog struct {
    ID           string
    AdminID      string
    AdminUsername string
    ActionType   string
    ActionDetails string
    IPAddress    string
    UserAgent    string
    CreatedAt    time.Time
}

// Admin представляет администратора системы
type Admin struct {
	ID           string
	Username     string
	Password     string
	Nickname     string
	IsActive     bool
	IsSuperadmin bool
	CreatedAt    time.Time
}

// UserRow представляет запись пользователя из БД
type UserRow struct {
	First   string
	Last    string
	State   string
	City    string
	Address string
	ZIP     string
	SSN     string
	DOB     string
}

// SearchResult представляет результаты поиска с пагинацией
type SearchResult struct {
	Rows       []UserRow
	Page       int
	TotalPages int
	HasPrev    bool
	HasNext    bool
	PrevPage   int
	NextPage   int
	// Добавляем параметры поиска, чтобы сохранять их при пагинации
	FirstName string
	LastName  string
	State     string
	City      string
	Address   string
	ZIP       string
	SSN       string
	DOB       string
}

// GetAllAdmins возвращает список всех администраторов
func GetAllAdmins(db *sql.DB) ([]Admin, error) {
	query := `
		SELECT 
			id, 
			username, 
			password, 
			nickname, 
			is_active, 
			is_superadmin, 
			created_at 
		FROM admins 
		ORDER BY is_superadmin DESC, created_at DESC
	`
	
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	
	var admins []Admin
	for rows.Next() {
		var admin Admin
		var isActive, isSuperadmin int
		
		err := rows.Scan(
			&admin.ID,
			&admin.Username,
			&admin.Password,
			&admin.Nickname,
			&isActive,
			&isSuperadmin,
			&admin.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		
		admin.IsActive = isActive == 1
		admin.IsSuperadmin = isSuperadmin == 1
		admins = append(admins, admin)
	}
	
	return admins, nil
}

// GetAdminByUsername находит администратора по имени пользователя
func GetAdminByUsername(db *sql.DB, username string) (*Admin, error) {
	query := `
		SELECT 
			id, 
			username, 
			password, 
			nickname, 
			is_active, 
			is_superadmin, 
			created_at 
		FROM admins 
		WHERE username = ?
	`
	
	var admin Admin
	var isActive, isSuperadmin int
	
	err := db.QueryRow(query, username).Scan(
		&admin.ID,
		&admin.Username,
		&admin.Password,
		&admin.Nickname,
		&isActive,
		&isSuperadmin,
		&admin.CreatedAt,
	)
	
	if err != nil {
		return nil, err
	}
	
	admin.IsActive = isActive == 1
	admin.IsSuperadmin = isSuperadmin == 1
	
	return &admin, nil
}

// CreateAdmin создает нового администратора
func CreateAdmin(db *sql.DB, admin Admin) error {
    // Обходим проблему с INSERT, используя HTTP интерфейс ClickHouse
    chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
    
    // Формируем SQL запрос
    isActive := 0
    if admin.IsActive {
        isActive = 1
    }
    
    isSuperadmin := 0
    if admin.IsSuperadmin {
        isSuperadmin = 1
    }
    
    id := uuid.New().String()
    createdAt := time.Now().Format("2006-01-02 15:04:05")
    
    query := fmt.Sprintf(`
        INSERT INTO admins (id, username, password, nickname, is_active, is_superadmin, created_at)
        VALUES ('%s', '%s', '%s', '%s', %d, %d, '%s')
    `, id, admin.Username, admin.Password, admin.Nickname, isActive, isSuperadmin, createdAt)
    
    // Отправляем запрос через HTTP
    resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
    if err != nil {
        return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
    }
    defer resp.Body.Close()
    
    // Проверяем ответ
    if resp.StatusCode != http.StatusOK {
        bodyBytes, _ := ioutil.ReadAll(resp.Body)
        return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
    }
    
    return nil
}

// UpdateAdminStatus обновляет статус активности администратора
func UpdateAdminStatus(db *sql.DB, id string, isActive bool) error {
    // Используем HTTP интерфейс ClickHouse
    chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
    
    // Преобразуем булево значение в число
    activeValue := 0
    if isActive {
        activeValue = 1
    }
    
    // Формируем запрос ALTER TABLE ... UPDATE
    query := fmt.Sprintf(`
        ALTER TABLE admins
        UPDATE is_active = %d WHERE id = '%s'
    `, activeValue, id)
    
    // Отправляем запрос через HTTP
    resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
    if err != nil {
        return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
    }
    defer resp.Body.Close()
    
    // Проверяем ответ
    if resp.StatusCode != http.StatusOK {
        bodyBytes, _ := ioutil.ReadAll(resp.Body)
        return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
    }
    
    return nil
}

// DeleteAdmin удаляет администратора
func DeleteAdmin(db *sql.DB, id string) error {
    // Используем HTTP интерфейс ClickHouse
    chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
    
    // Формируем запрос ALTER TABLE ... DELETE
    query := fmt.Sprintf(`
        ALTER TABLE admins
        DELETE WHERE id = '%s' AND is_superadmin = 0
    `, id)
    
    // Отправляем запрос через HTTP
    resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
    if err != nil {
        return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
    }
    defer resp.Body.Close()
    
    // Проверяем ответ
    if resp.StatusCode != http.StatusOK {
        bodyBytes, _ := ioutil.ReadAll(resp.Body)
        return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
    }
    
    return nil
}

// LogAction добавляет запись в журнал действий
func LogAction(db *sql.DB, log ActivityLog) error {
    // Используем HTTP интерфейс ClickHouse
    chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
    
    // Генерируем UUID
    id := uuid.New().String()
    
    // Формируем запрос INSERT
    query := fmt.Sprintf(`
        INSERT INTO activity_logs (id, admin_id, admin_username, action_type, action_details, ip_address, user_agent, created_at)
        VALUES ('%s', '%s', '%s', '%s', '%s', '%s', '%s', now())
    `, id, log.AdminID, log.AdminUsername, log.ActionType, log.ActionDetails, log.IPAddress, log.UserAgent)
    
    // Отправляем запрос через HTTP
    resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
    if err != nil {
        return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
    }
    defer resp.Body.Close()
    
    // Проверяем ответ
    if resp.StatusCode != http.StatusOK {
        bodyBytes, _ := ioutil.ReadAll(resp.Body)
        return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
    }
    
    return nil
}

// GetActivityLogs возвращает записи журнала действий с пагинацией
func GetActivityLogs(db *sql.DB, page, pageSize int, filterAdmin string, filterAction string, fromDate, toDate string) ([]ActivityLog, int, error) {
    // Рассчитываем смещение для пагинации
    offset := (page - 1) * pageSize
    
    // Базовый запрос
    query := `
        SELECT id, admin_id, admin_username, action_type, action_details, ip_address, user_agent, created_at
        FROM activity_logs
        WHERE 1=1
    `
    countQuery := `
        SELECT count()
        FROM activity_logs
        WHERE 1=1
    `
    
    // Добавляем фильтры, если они указаны
    if filterAdmin != "" {
        filter := fmt.Sprintf(" AND admin_username LIKE '%%%s%%'", filterAdmin)
        query += filter
        countQuery += filter
    }
    
    if filterAction != "" {
        filter := fmt.Sprintf(" AND action_type = '%s'", filterAction)
        query += filter
        countQuery += filter
    }
    
    if fromDate != "" {
        filter := fmt.Sprintf(" AND created_at >= parseDateTimeBestEffort('%s')", fromDate)
        query += filter
        countQuery += filter
    }
    
    if toDate != "" {
        filter := fmt.Sprintf(" AND created_at <= parseDateTimeBestEffort('%s')", toDate)
        query += filter
        countQuery += filter
    }
    
    // Добавляем сортировку и пагинацию
    query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT %d OFFSET %d", pageSize, offset)
    
    // Получаем данные
    rows, err := db.Query(query)
    if err != nil {
        return nil, 0, err
    }
    defer rows.Close()
    
    var logs []ActivityLog
    for rows.Next() {
        var log ActivityLog
        err := rows.Scan(
            &log.ID,
            &log.AdminID,
            &log.AdminUsername,
            &log.ActionType,
            &log.ActionDetails,
            &log.IPAddress,
            &log.UserAgent,
            &log.CreatedAt,
        )
        if err != nil {
            return nil, 0, err
        }
        logs = append(logs, log)
    }
    
    // Получаем общее количество записей для пагинации
    var total int
    err = db.QueryRow(countQuery).Scan(&total)
    if err != nil {
        return nil, 0, err
    }
    
    return logs, total, nil
}

// GetSettings возвращает список всех настроек системы
func GetSettings(db *sql.DB) ([]SystemSetting, error) {
    query := `
        SELECT key, value, description, updated_at, updated_by
        FROM system_settings
        ORDER BY key
    `
    
    rows, err := db.Query(query)
    if err != nil {
        return nil, err
    }
    defer rows.Close()
    
    var settings []SystemSetting
    for rows.Next() {
        var setting SystemSetting
        err := rows.Scan(
            &setting.Key,
            &setting.Value,
            &setting.Description,
            &setting.UpdatedAt,
            &setting.UpdatedBy,
        )
        if err != nil {
            return nil, err
        }
        settings = append(settings, setting)
    }
    
    return settings, nil
}

// UpdateSetting обновляет значение настройки
func UpdateSetting(db *sql.DB, key, value, updatedBy string) error {
    // Используем HTTP интерфейс ClickHouse
    chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
    
    // Формируем запрос ALTER TABLE
    query := fmt.Sprintf(`
        ALTER TABLE system_settings
        UPDATE value = '%s', updated_at = now(), updated_by = '%s'
        WHERE key = '%s'
    `, value, updatedBy, key)
    
    // Отправляем запрос через HTTP
    resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
    if err != nil {
        return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
    }
    defer resp.Body.Close()
    
    // Проверяем ответ
    if resp.StatusCode != http.StatusOK {
        bodyBytes, _ := ioutil.ReadAll(resp.Body)
        return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
    }
    
    return nil
}

// GetSettingValue возвращает значение конкретной настройки
func GetSettingValue(db *sql.DB, key string) (string, error) {
    var value string
    err := db.QueryRow("SELECT value FROM system_settings WHERE key = ?", key).Scan(&value)
    return value, err
}
