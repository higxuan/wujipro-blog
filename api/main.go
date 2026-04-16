package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultPort    = "8080"
	defaultRepoDir = "/data/wujipro-blog"
)

// ArticleRequest 文章提交请求
type ArticleRequest struct {
	Title       string   `json:"title"`
	Content     string   `json:"content"`     // Markdown 正文
	Tags        []string `json:"tags"`        // 标签
	Category    string   `json:"category"`    // 分类
	Summary     string   `json:"summary"`     // 摘要
	Date        string   `json:"date"`        // 可选，默认当前时间 RFC3339
	Author      string   `json:"author"`      // 可选
	Draft       bool     `json:"draft"`       // 是否草稿，默认 false
	SourceAgent string   `json:"sourceAgent"` // 来源 Agent 标识
}

// ArticleResponse 文章提交响应
type ArticleResponse struct {
	Success  bool   `json:"success"`
	Message  string `json:"message"`
	Slug     string `json:"slug,omitempty"`
	Filepath string `json:"filepath,omitempty"`
	URL      string `json:"url,omitempty"`
}

var (
	apiKey     string
	repoDir    string
	baseURL    string
	hmacSecret string
)

func main() {
	apiKey = os.Getenv("BLOG_API_KEY")
	if apiKey == "" {
		log.Println("WARNING: BLOG_API_KEY not set, API is open!")
	}
	hmacSecret = os.Getenv("BLOG_HMAC_SECRET")
	repoDir = getEnv("BLOG_REPO_DIR", defaultRepoDir)
	baseURL = getEnv("BLOG_BASE_URL", "https://higxuan.github.io/wujipro-blog/")
	port := getEnv("BLOG_API_PORT", defaultPort)

	http.HandleFunc("/api/posts", corsMiddleware(authMiddleware(handleCreatePost)))
	http.HandleFunc("/api/health", handleHealth)

	log.Printf("📝 Blog API listening on :%s", port)
	log.Printf("   Repo dir: %s", repoDir)
	log.Printf("   Base URL: %s", baseURL)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	jsonResp(w, http.StatusOK, ArticleResponse{
		Success: true,
		Message: "Blog API is running",
	})
}

func handleCreatePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Only POST allowed")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)) // 2MB limit
	if err != nil {
		jsonError(w, http.StatusBadRequest, "Failed to read body")
		return
	}

	var req ArticleRequest
	if err := json.Unmarshal(body, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}

	if req.Title == "" || req.Content == "" {
		jsonError(w, http.StatusBadRequest, "title and content are required")
		return
	}

	// 生成 slug
	slug := slugify(req.Title)
	if slug == "" {
		slug = uuid.New().String()[:8]
	}

	// 确定日期
	dateStr := req.Date
	if dateStr == "" {
		dateStr = time.Now().Format(time.RFC3339)
	}

	// 生成 front matter + content
	frontMatter := buildFrontMatter(req, slug, dateStr)
	fullContent := frontMatter + "\n" + req.Content + "\n"

	// 写入文件
	postsDir := filepath.Join(repoDir, "content", "posts")
	filename := slug + ".md"
	filePath := filepath.Join(postsDir, filename)

	if err := os.MkdirAll(postsDir, 0755); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to create posts dir: "+err.Error())
		return
	}

	if err := os.WriteFile(filePath, []byte(fullContent), 0644); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to write file: "+err.Error())
		return
	}

	// Git commit & push
	author := "blog-api"
	if req.Author != "" {
		author = req.Author
	}
	agentInfo := ""
	if req.SourceAgent != "" {
		agentInfo = fmt.Sprintf(" (via %s)", req.SourceAgent)
	}

	commitMsg := fmt.Sprintf("post: %s%s", req.Title, agentInfo)
	if err := gitCommitAndPush(repoDir, filename, commitMsg, author); err != nil {
		jsonError(w, http.StatusInternalServerError, "Git push failed: "+err.Error())
		return
	}

	// 文章 URL（GitHub Pages 路径格式）
	articleURL := baseURL + "posts/" + slug + "/"

	log.Printf("✅ New post: %s → %s", slug, articleURL)

	jsonResp(w, http.StatusCreated, ArticleResponse{
		Success:  true,
		Message:  "Article published successfully",
		Slug:     slug,
		Filepath: filePath,
		URL:      articleURL,
	})
}

func buildFrontMatter(req ArticleRequest, slug, dateStr string) string {
	lines := []string{"---"}
	lines = append(lines, fmt.Sprintf("title: %q", req.Title))
	lines = append(lines, fmt.Sprintf("date: %s", dateStr))
	lines = append(lines, fmt.Sprintf("draft: %v", req.Draft))

	if len(req.Tags) > 0 {
		tagsJSON, _ := json.Marshal(req.Tags)
		lines = append(lines, fmt.Sprintf("tags: %s", string(tagsJSON)))
	}
	if req.Category != "" {
		lines = append(lines, fmt.Sprintf("categories: [%q]", req.Category))
	}
	if req.Summary != "" {
		lines = append(lines, fmt.Sprintf("summary: %q", req.Summary))
	}
	if req.Author != "" {
		lines = append(lines, fmt.Sprintf("author: %q", req.Author))
	}

	lines = append(lines, "---")
	return strings.Join(lines, "\n")
}

func gitCommitAndPush(repoDir, filename, commitMsg, author string) error {
	postsPath := filepath.Join("content", "posts", filename)

	cmds := [][]string{
		{"git", "add", postsPath},
		{"git", "-c", "user.name=" + author, "-c", "user.email=blog-api@wujipro.blog",
			"commit", "-m", commitMsg},
		{"git", "push", "origin", "main"},
	}

	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %s: %w", args[1], string(output), err)
		}
	}
	return nil
}

func slugify(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	// 替换常见分隔符
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, "——", "-")
	s = strings.ReplaceAll(s, "—", "-")

	// 移除非字母数字和中文字符
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x4e00 {
			b.WriteRune(r)
			prevDash = false
		} else if r == '-' && !prevDash {
			b.WriteRune(r)
			prevDash = true
		}
	}
	result := strings.Trim(b.String(), "-")
	if len(result) > 100 {
		result = result[:100]
	}
	return result
}

func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, X-HMAC-Signature")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}

func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if apiKey == "" {
			next(w, r)
			return
		}

		// 方式1：API Key header
		if key := r.Header.Get("X-API-Key"); key != "" {
			if hmac.Equal([]byte(key), []byte(apiKey)) {
				next(w, r)
				return
			}
		}

		// 方式2：HMAC 签名验证
		if hmacSecret != "" {
			sig := r.Header.Get("X-HMAC-Signature")
			if sig != "" {
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(strings.NewReader(string(body)))
				mac := hmac.New(sha256.New, []byte(hmacSecret))
				mac.Write(body)
				expected := hex.EncodeToString(mac.Sum(nil))
				if hmac.Equal([]byte(sig), []byte(expected)) {
					next(w, r)
					return
				}
			}
		}

		jsonError(w, http.StatusUnauthorized, "Unauthorized: invalid or missing API key")
	}
}

func jsonResp(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	jsonResp(w, status, ArticleResponse{Success: false, Message: msg})
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
