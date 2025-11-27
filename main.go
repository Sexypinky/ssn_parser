package main

import (
    "database/sql"
    "fmt"
    "html/template"
    "log"
    "net/http"
    "strconv"
    "strings"
    "time"
    "io"

    _ "github.com/ClickHouse/clickhouse-go"
)

// setupDatabase создает необходимые таблицы, если они не существуют
// setupDatabase создает необходимые таблицы, если они не существуют
func setupDatabase(db *sql.DB) error {
    // Проверяем существующую структуру таблицы admins
    var hasCorrectStructure bool
    row := db.QueryRow("SELECT count() FROM system.columns WHERE database = currentDatabase() AND table = 'admins' AND name IN ('id', 'username', 'password', 'nickname', 'is_active', 'is_superadmin', 'created_at')")
    var columnCount int
    if err := row.Scan(&columnCount); err != nil {
        return fmt.Errorf("ошибка проверки структуры таблицы: %w", err)
    }
    
    hasCorrectStructure = columnCount == 7 // Должно быть 7 колонок
    
    if !hasCorrectStructure {
        // Если таблица существует, но структура неверна, удаляем её
        if columnCount > 0 {
            if _, err := db.Exec("DROP TABLE IF EXISTS admins"); err != nil {
                return fmt.Errorf("ошибка удаления таблицы admins: %w", err)
            }
        }
        
        // Создаем таблицу с правильной структурой для ClickHouse
        // PRIMARY KEY должен быть префиксом ORDER BY
        _, err := db.Exec(`
            CREATE TABLE IF NOT EXISTS admins (
                id UUID DEFAULT generateUUIDv4(),
                username String,
                password String,
                nickname String,
                is_active UInt8 DEFAULT 1,
                is_superadmin UInt8 DEFAULT 0,
                created_at DateTime DEFAULT now()
            ) ENGINE = MergeTree()
            ORDER BY (id, username)
        `)
        if err != nil {
            return fmt.Errorf("ошибка создания таблицы admins: %w", err)
        }
        
        // Проверяем, существует ли уже администратор с именем 'admin'
        var count int
        err = db.QueryRow("SELECT count() FROM admins WHERE username = 'admin'").Scan(&count)
        if err != nil {
            // Если таблица только что создана, может не быть записей
            count = 0
        }
        
        // Добавляем главного администратора, если его еще нет
        if count == 0 {
            // Используем HTTP интерфейс ClickHouse
            chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
            
            // Формируем запрос INSERT
            query := fmt.Sprintf(`
                INSERT INTO admins (id, username, password, nickname, is_superadmin, is_active, created_at)
                VALUES (generateUUIDv4(), 'admin', 'secret123', 'Главный администратор', 1, 1, now())
            `)
            
            // Отправляем запрос через HTTP
            resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
            if err != nil {
                return fmt.Errorf("ошибка при отправке HTTP запроса: %w", err)
            }
            defer resp.Body.Close()
            
            // Проверяем ответ
            if resp.StatusCode != http.StatusOK {
                bodyBytes, _ := io.ReadAll(resp.Body)
                return fmt.Errorf("ошибка ClickHouse: %s", string(bodyBytes))
            }
        }
    }
    
    // Создаем таблицу для журнала действий
    _, err := db.Exec(`
        CREATE TABLE IF NOT EXISTS activity_logs (
            id UUID DEFAULT generateUUIDv4(),
            admin_id String,
            admin_username String,
            action_type String,
            action_details String,
            ip_address String,
            user_agent String,
            created_at DateTime DEFAULT now()
        ) ENGINE = MergeTree()
        ORDER BY (created_at, id)
    `)
    if err != nil {
        return fmt.Errorf("ошибка создания таблицы журнала действий: %w", err)
    }
    
    // Создаем таблицу для настроек системы
    _, err = db.Exec(`
        CREATE TABLE IF NOT EXISTS system_settings (
            key String,
            value String,
            description String,
            updated_at DateTime DEFAULT now(),
            updated_by String
        ) ENGINE = MergeTree()
        ORDER BY key
    `)
    if err != nil {
        return fmt.Errorf("ошибка создания таблицы настроек: %w", err)
    }
    
    // Добавляем базовые настройки, если их нет
    defaultSettings := []struct {
        Key         string
        Value       string
        Description string
    }{
        {"app_name", "Система поиска пользователей", "Название приложения"},
        {"session_timeout", "24", "Время жизни сессии в часах"},
        {"page_size", "50", "Количество записей на странице"},
        {"allow_export", "true", "Разрешить экспорт данных"},
        {"maintenance_mode", "false", "Режим обслуживания"},
    }
    
    for _, setting := range defaultSettings {
        var count int
        err = db.QueryRow("SELECT count() FROM system_settings WHERE key = ?", setting.Key).Scan(&count)
        if err != nil || count == 0 {
            // Используем HTTP интерфейс для вставки
            chURL := fmt.Sprintf("http://%s:8123", AppConfig.DBHost)
            query := fmt.Sprintf(`
                INSERT INTO system_settings (key, value, description, updated_at, updated_by)
                VALUES ('%s', '%s', '%s', now(), 'system')
            `, setting.Key, setting.Value, setting.Description)
            
            resp, err := http.Post(chURL, "text/plain", strings.NewReader(query))
            if err != nil {
                return fmt.Errorf("ошибка при добавлении настройки %s: %w", setting.Key, err)
            }
            resp.Body.Close()
        }
    }
    
    return nil
}

// Создаем карту функций для шаблонов
var templateFuncs = template.FuncMap{
    "toUpper": strings.ToUpper,
    "slice": func(s string, i, j int) string {
        if i >= len(s) {
            return ""
        }
        if j > len(s) {
            j = len(s)
        }
        return s[i:j]
    },
    "formatDate": func(t time.Time) string {
        return t.Format("02.01.2006 15:04")
    },
}

// Инициализируем шаблоны с функциями
var templates = template.Must(template.New("").Funcs(templateFuncs).ParseGlob("templates/*.html"))

var db *sql.DB

func main() {
    var err error
    db, err = sql.Open("clickhouse", GetDBConnectionString())
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Проверяем соединение с БД
    if err := db.Ping(); err != nil {
        log.Fatal("Не удалось подключиться к БД:", err)
    }
    
    // Настраиваем базу данных
    if err := setupDatabase(db); err != nil {
        log.Fatal("Ошибка настройки базы данных:", err)
    }

    // Регистрируем обработчики
    http.HandleFunc("/login", loginHandler)
    http.HandleFunc("/logout", logoutHandler)
    http.HandleFunc("/", authMiddleware(indexHandler))
    http.HandleFunc("/search", authMiddleware(searchHandler))
    
    // Добавляем обработчики для админ-панели
    http.HandleFunc("/admin/", authMiddleware(adminRequired(adminIndexHandler)))
    http.HandleFunc("/admin/users", authMiddleware(adminRequired(adminUsersHandler)))
    http.HandleFunc("/admin/add", authMiddleware(superAdminRequired(adminAddHandler)))
    http.HandleFunc("/admin/toggle", authMiddleware(superAdminRequired(adminToggleHandler)))
    http.HandleFunc("/admin/delete", authMiddleware(superAdminRequired(adminDeleteHandler)))

    // Добавляем обработчики для журнала действий и настроек
    http.HandleFunc("/admin/logs", authMiddleware(superAdminRequired(adminLogsHandler)))
    http.HandleFunc("/admin/settings", authMiddleware(superAdminRequired(adminSettingsHandler)))
    http.HandleFunc("/admin/settings/update", authMiddleware(superAdminRequired(adminSettingsUpdateHandler)))
    
    // Обработчик статических файлов
    http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

    // Определяем порт и запускаем сервер
    port := 80
    fmt.Printf("Сервер запущен на порту :%d\n", port)
    log.Fatal(http.ListenAndServe(fmt.Sprintf(":%d", port), nil))
}

// loginHandler обрабатывает авторизацию пользователя
func loginHandler(w http.ResponseWriter, r *http.Request) {
    if r.Method == "POST" {
        username := r.FormValue("username")
        password := r.FormValue("password")
        
        // Ищем админа в базе
        admin, err := GetAdminByUsername(db, username)
        if err == nil && admin.Password == password && admin.IsActive {
            // Сохраняем информацию о пользователе в куки
            expiration := time.Now().Add(time.Hour * time.Duration(AppConfig.SessionTimeout))
            
            // Основной куки для авторизации
            http.SetCookie(w, &http.Cookie{
                Name:     "auth",
                Value:    "OK",
                Expires:  expiration,
                HttpOnly: true,
            })
            
            // Сохраняем ID пользователя
            http.SetCookie(w, &http.Cookie{
                Name:     "user_id",
                Value:    admin.ID,
                Expires:  expiration,
                HttpOnly: true,
            })
            
            // Сохраняем имя пользователя
            http.SetCookie(w, &http.Cookie{
                Name:     "username",
                Value:    admin.Username,
                Expires:  expiration,
                HttpOnly: true,
            })
            
            // Сохраняем признак суперадмина
            isSuperAdmin := "0"
            if admin.IsSuperadmin {
                isSuperAdmin = "1"
            }
            http.SetCookie(w, &http.Cookie{
                Name:     "is_superadmin",
                Value:    isSuperAdmin,
                Expires:  expiration,
                HttpOnly: true,
            })
            
            // Перенаправляем на главную страницу
            http.Redirect(w, r, "/", http.StatusSeeOther)
            return
        }
        
        // В случае ошибки авторизации, добавляем сообщение об ошибке
        data := struct{ Error string }{"Неверное имя пользователя или пароль"}
        templates.ExecuteTemplate(w, "login.html", data)
        return
    }
    
    // Для GET-запроса просто показываем форму
    templates.ExecuteTemplate(w, "login.html", nil)
}

// logoutHandler обрабатывает выход пользователя
func logoutHandler(w http.ResponseWriter, r *http.Request) {
    // Удаляем все куки
    for _, cookie := range []string{"auth", "user_id", "username", "is_superadmin"} {
        http.SetCookie(w, &http.Cookie{
            Name:     cookie,
            Value:    "",
            Path:     "/",
            MaxAge:   -1,
            HttpOnly: true,
        })
    }
    
    http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// authMiddleware проверяет авторизацию пользователя
func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        cookie, err := r.Cookie("auth")
        if err != nil || cookie.Value != "OK" {
            http.Redirect(w, r, "/login", http.StatusSeeOther)
            return
        }
        next(w, r)
    }
}

// adminRequired проверяет, что пользователь является админом
func adminRequired(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        // Проверка уже выполнена в authMiddleware, так что здесь
        // можно просто вызвать следующий обработчик
        next(w, r)
    }
}

// superAdminRequired проверяет, что пользователь является суперадмином
func superAdminRequired(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        cookie, err := r.Cookie("is_superadmin")
        if err != nil || cookie.Value != "1" {
            http.Error(w, "Доступ запрещен: требуются права суперадмина", http.StatusForbidden)
            return
        }
        next(w, r)
    }
}

// indexHandler отображает главную страницу
func indexHandler(w http.ResponseWriter, r *http.Request) {
    // Получаем информацию о текущем пользователе
    username := "Админ"
    if cookie, err := r.Cookie("username"); err == nil {
        username = cookie.Value
    }
    
    isSuperAdmin := false
    if cookie, err := r.Cookie("is_superadmin"); err == nil && cookie.Value == "1" {
        isSuperAdmin = true
    }
    
    data := struct {
        Username     string
        IsSuperAdmin bool
    }{
        Username:     username,
        IsSuperAdmin: isSuperAdmin,
    }
    
    templates.ExecuteTemplate(w, "index.html", data)
}

// searchHandler обрабатывает поиск пользователей
func searchHandler(w http.ResponseWriter, r *http.Request) {
    // Размер страницы и номер текущей страницы
    pageSize := AppConfig.PageSize
    page := 1
    if p := r.URL.Query().Get("page"); p != "" {
        page, _ = strconv.Atoi(p)
        if page < 1 {
            page = 1
        }
    }
    offset := (page - 1) * pageSize

    // Базовые запросы для поиска и подсчета
    baseQuery := "SELECT first_name, last_name, state, city, address, zip, ssn, dob FROM users WHERE 1=1"
    countQuery := "SELECT count() FROM users WHERE 1=1"
    filters := ""
    params := []interface{}{}

    // Получаем параметры поиска из формы
    firstName := r.URL.Query().Get("first_name")
    lastName := r.URL.Query().Get("last_name")
    state := r.URL.Query().Get("state")
    city := r.URL.Query().Get("city")
    address := r.URL.Query().Get("address")
    zip := r.URL.Query().Get("zip")
    ssn := r.URL.Query().Get("ssn")
    dob := r.URL.Query().Get("dob")
    
    // Добавляем фильтры для всех полей
    filterFields := map[string]string{
        "first_name": firstName,
        "last_name": lastName,
        "state": state,
        "city": city,
        "address": address,
        "zip": zip,
        "ssn": ssn,
        "dob": dob,
    }
    
    for field, value := range filterFields {
        if value != "" {
            filters += fmt.Sprintf(" AND %s ILIKE ?", field)
            params = append(params, "%"+value+"%")
        }
    }

    // Выполняем запрос к базе данных
    rows, err := db.Query(baseQuery+filters+" LIMIT ? OFFSET ?", append(params, pageSize, offset)...)
    if err != nil {
        http.Error(w, "Ошибка выполнения запроса: "+err.Error(), 500)
        return
    }
    defer rows.Close()

    // Собираем результаты
    var results []UserRow
    for rows.Next() {
        var r UserRow
        err := rows.Scan(&r.First, &r.Last, &r.State, &r.City, &r.Address, &r.ZIP, &r.SSN, &r.DOB)
        if err != nil {
            http.Error(w, "Ошибка чтения данных: "+err.Error(), 500)
            return
        }
        results = append(results, r)
    }

    // Получаем общее число строк для пагинации
    row := db.QueryRow(countQuery+filters, params...)
    var total int
    err = row.Scan(&total)
    if err != nil {
        http.Error(w, "Ошибка подсчета строк: "+err.Error(), 500)
        return
    }

    // Вычисляем параметры пагинации
    totalPages := (total + pageSize - 1) / pageSize
    if totalPages == 0 {
        totalPages = 1
    }

    // Формируем URL для пагинации с сохранением параметров поиска
    queryParams := r.URL.Query()
    queryParams.Del("page") // Удаляем page, чтобы не дублировать его
    queryString := queryParams.Encode()
    
    // Добавляем разделитель, если есть параметры
    if queryString != "" {
        queryString = "&" + queryString
    }

    data := SearchResult{
        Rows:       results,
        Page:       page,
        TotalPages: totalPages,
        HasPrev:    page > 1,
        HasNext:    page < totalPages,
        PrevPage:   page - 1,
        NextPage:   page + 1,
        // Сохраняем параметры поиска
        FirstName: firstName,
        LastName:  lastName,
        State:     state,
        City:      city,
        Address:   address,
        ZIP:       zip,
        SSN:       ssn,
        DOB:       dob,
    }

    // Если нет результатов, добавляем информационное сообщение
    if len(results) == 0 {
        templates.ExecuteTemplate(w, "results.html", struct {
            SearchResult
            NoResults bool
            QueryString string
        }{data, true, queryString})
        return
    }

    templates.ExecuteTemplate(w, "results.html", struct {
        SearchResult
        NoResults bool
        QueryString string
    }{data, false, queryString})
}

// adminIndexHandler отображает главную страницу админ-панели
func adminIndexHandler(w http.ResponseWriter, r *http.Request) {
    isSuperAdmin := false
    if cookie, err := r.Cookie("is_superadmin"); err == nil && cookie.Value == "1" {
        isSuperAdmin = true
    }
    
    data := struct {
        IsSuperAdmin bool
    }{
        IsSuperAdmin: isSuperAdmin,
    }
    
    templates.ExecuteTemplate(w, "admin_index.html", data)
}

// adminUsersHandler отображает список администраторов
func adminUsersHandler(w http.ResponseWriter, r *http.Request) {
    // Получаем всех администраторов
    admins, err := GetAllAdmins(db)
    if err != nil {
        http.Error(w, "Ошибка получения списка администраторов: "+err.Error(), 500)
        return
    }
    
    // Проверяем, является ли текущий пользователь суперадмином
    isSuperAdmin := false
    if cookie, err := r.Cookie("is_superadmin"); err == nil && cookie.Value == "1" {
        isSuperAdmin = true
    }
    
    // Получаем ID текущего пользователя
    currentUserID := ""
    if cookie, err := r.Cookie("user_id"); err == nil {
        currentUserID = cookie.Value
    }
    
    data := struct {
        Admins       []Admin
        IsSuperAdmin bool
        CurrentUserID string
    }{
        Admins:       admins,
        IsSuperAdmin: isSuperAdmin,
        CurrentUserID: currentUserID,
    }
    
    templates.ExecuteTemplate(w, "admin_users.html", data)
}

// adminAddHandler обрабатывает добавление нового администратора
func adminAddHandler(w http.ResponseWriter, r *http.Request) {
    if r.Method == "POST" {
        // Генерируем уникальное имя пользователя
        nickname := r.FormValue("nickname")
        if nickname == "" {
            nickname = "Админ"
        }
        
        // Генерируем имя пользователя на основе никнейма
        username := generateUsername(nickname)
        
        // Генерируем случайный пароль
        password, err := GenerateRandomPassword(AppConfig.PasswordGenLength)
        if err != nil {
            http.Error(w, "Ошибка генерации пароля: "+err.Error(), 500)
            return
        }
        
        // Создаем нового администратора
        admin := Admin{
            Username:     username,
            Password:     password,
            Nickname:     nickname,
            IsActive:     true,
            IsSuperadmin: false,
        }
        
        err = CreateAdmin(db, admin)
        if err != nil {
            http.Error(w, "Ошибка создания администратора: "+err.Error(), 500)
            return
        }
        
        // Показываем страницу с данными нового администратора
        data := struct {
            Username string
            Password string
            Nickname string
        }{
            Username: username,
            Password: password,
            Nickname: nickname,
        }
        
        templates.ExecuteTemplate(w, "admin_created.html", data)
        return
    }
    
    // Для GET-запроса показываем форму добавления
    templates.ExecuteTemplate(w, "admin_add.html", nil)
}

// adminToggleHandler обрабатывает блокировку/разблокировку администратора
func adminToggleHandler(w http.ResponseWriter, r *http.Request) {
    id := r.URL.Query().Get("id")
    action := r.URL.Query().Get("action")
    
    if id == "" || (action != "activate" && action != "deactivate") {
        http.Error(w, "Некорректные параметры запроса", 400)
        return
    }
    
    isActive := action == "activate"
    err := UpdateAdminStatus(db, id, isActive)
    if err != nil {
        http.Error(w, "Ошибка обновления статуса: "+err.Error(), 500)
        return
    }
    
    http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

// adminDeleteHandler обрабатывает удаление администратора
func adminDeleteHandler(w http.ResponseWriter, r *http.Request) {
    id := r.URL.Query().Get("id")
    
    if id == "" {
        http.Error(w, "Не указан ID администратора", 400)
        return
    }
    
    err := DeleteAdmin(db, id)
    if err != nil {
        http.Error(w, "Ошибка удаления администратора: "+err.Error(), 500)
        return
    }
    
    http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
}

// generateUsername генерирует уникальное имя пользователя на основе никнейма
func generateUsername(nickname string) string {
    // Транслитерация и очистка никнейма
    clean := strings.ToLower(nickname)
    clean = strings.Replace(clean, " ", "_", -1)
    // Ограничиваем длину и добавляем уникальный суффикс
    if len(clean) > 10 {
        clean = clean[:10]
    }
    
    timestamp := time.Now().UnixNano() / 1000000
    return fmt.Sprintf("%s_%d", clean, timestamp)
}

// adminLogsHandler отображает журнал действий
func adminLogsHandler(w http.ResponseWriter, r *http.Request) {
    // Получаем параметры пагинации и фильтрации
    page := 1
    if p := r.URL.Query().Get("page"); p != "" {
        page, _ = strconv.Atoi(p)
        if page < 1 {
            page = 1
        }
    }
    
    pageSize := AppConfig.PageSize
    
    filterAdmin := r.URL.Query().Get("admin")
    filterAction := r.URL.Query().Get("action")
    fromDate := r.URL.Query().Get("from")
    toDate := r.URL.Query().Get("to")
    
    // Получаем записи журнала
    logs, total, err := GetActivityLogs(db, page, pageSize, filterAdmin, filterAction, fromDate, toDate)
    if err != nil {
        http.Error(w, "Ошибка получения журнала: "+err.Error(), 500)
        return
    }
    
    // Вычисляем параметры пагинации
    totalPages := (total + pageSize - 1) / pageSize
    if totalPages == 0 {
        totalPages = 1
    }
    
    // Получаем информацию о текущем пользователе
    username := "Админ"
    if cookie, err := r.Cookie("username"); err == nil {
        username = cookie.Value
    }
    
    // Формируем данные для шаблона
    data := struct {
        Logs        []ActivityLog
        Page        int
        TotalPages  int
        HasPrev     bool
        HasNext     bool
        PrevPage    int
        NextPage    int
        FilterAdmin string
        FilterAction string
        FromDate    string
        ToDate      string
        Username    string
        Total       int
    }{
        Logs:        logs,
        Page:        page,
        TotalPages:  totalPages,
        HasPrev:     page > 1,
        HasNext:     page < totalPages,
        PrevPage:    page - 1,
        NextPage:    page + 1,
        FilterAdmin: filterAdmin,
        FilterAction: filterAction,
        FromDate:    fromDate,
        ToDate:      toDate,
        Username:    username,
        Total:       total,
    }
    
    // Логируем действие просмотра журнала
    userID := ""
    if cookie, err := r.Cookie("user_id"); err == nil {
        userID = cookie.Value
    }
    
    // Получаем IP и User-Agent
    ipAddress := r.RemoteAddr
    if forwardedFor := r.Header.Get("X-Forwarded-For"); forwardedFor != "" {
        ipAddress = forwardedFor
    }
    
    userAgent := r.UserAgent()
    
    // Записываем в лог
    logEntry := ActivityLog{
        AdminID:      userID,
        AdminUsername: username,
        ActionType:   "view_logs",
        ActionDetails: fmt.Sprintf("Просмотр журнала действий (страница %d)", page),
        IPAddress:    ipAddress,
        UserAgent:    userAgent,
    }
    
    LogAction(db, logEntry)
    
    templates.ExecuteTemplate(w, "admin_logs.html", data)
}

// adminSettingsHandler отображает настройки системы
func adminSettingsHandler(w http.ResponseWriter, r *http.Request) {
    // Получаем список настроек
    settings, err := GetSettings(db)
    if err != nil {
        http.Error(w, "Ошибка получения настроек: "+err.Error(), 500)
        return
    }
    
    // Получаем информацию о текущем пользователе
    username := "Админ"
    if cookie, err := r.Cookie("username"); err == nil {
        username = cookie.Value
    }
    
    userID := ""
    if cookie, err := r.Cookie("user_id"); err == nil {
        userID = cookie.Value
    }
    
    // Формируем данные для шаблона
    data := struct {
        Settings []SystemSetting
        Username string
    }{
        Settings: settings,
        Username: username,
    }
    
    // Логируем действие просмотра настроек
    ipAddress := r.RemoteAddr
    if forwardedFor := r.Header.Get("X-Forwarded-For"); forwardedFor != "" {
        ipAddress = forwardedFor
    }
    
    userAgent := r.UserAgent()
    
    logEntry := ActivityLog{
        AdminID:      userID,
        AdminUsername: username,
        ActionType:   "view_settings",
        ActionDetails: "Просмотр настроек системы",
        IPAddress:    ipAddress,
        UserAgent:    userAgent,
    }
    
    LogAction(db, logEntry)
    
    templates.ExecuteTemplate(w, "admin_settings.html", data)
}

// adminSettingsUpdateHandler обрабатывает обновление настроек системы
func adminSettingsUpdateHandler(w http.ResponseWriter, r *http.Request) {
    if r.Method != "POST" {
        http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
        return
    }
    
    // Получаем ключ и новое значение
    key := r.FormValue("key")
    value := r.FormValue("value")
    
    if key == "" || value == "" {
        http.Error(w, "Не указаны ключ или значение", http.StatusBadRequest)
        return
    }
    
    // Получаем имя текущего пользователя
    username := "Админ"
    if cookie, err := r.Cookie("username"); err == nil {
        username = cookie.Value
    }
    
    userID := ""
    if cookie, err := r.Cookie("user_id"); err == nil {
        userID = cookie.Value
    }
    
    // Обновляем настройку
    err := UpdateSetting(db, key, value, username)
    if err != nil {
        http.Error(w, "Ошибка обновления настройки: "+err.Error(), 500)
        return
    }
    
    // Логируем действие обновления настройки
    ipAddress := r.RemoteAddr
    if forwardedFor := r.Header.Get("X-Forwarded-For"); forwardedFor != "" {
        ipAddress = forwardedFor
    }
    
    userAgent := r.UserAgent()
    
    logEntry := ActivityLog{
        AdminID:      userID,
        AdminUsername: username,
        ActionType:   "update_setting",
        ActionDetails: fmt.Sprintf("Обновление настройки %s = %s", key, value),
        IPAddress:    ipAddress,
        UserAgent:    userAgent,
    }
    
    LogAction(db, logEntry)
    
    // Перенаправляем обратно на страницу настроек
    http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
}
