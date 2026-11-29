package handlers

import (
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/viettungvuong/emiumuagi-user-service/database"
	"github.com/viettungvuong/emiumuagi-user-service/internal"
	"github.com/viettungvuong/emiumuagi-user-service/models"
)

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type SignupRequest struct {
	Username string `json:"username" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

// SignUp's fields again, plus the OTP it emailed
type VerifySignupRequest struct {
	SignupRequest
	OTP string `json:"otp" binding:"required,len=6,numeric"`
}

const minPasswordLength = 6

// Usernames are case insensitive: "Tung" and "tung" are one account. New ones are
// stored lowercased; lookups go through lower(id) so older mixed-case IDs still match.
func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// What login takes for an email rather than a username
var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// Login tells usernames and emails apart by the @, so a new username can't have one
func badUsername(c *gin.Context, username string) bool {
	if strings.Contains(username, "@") {
		log.Printf("[auth] %s: username %q has an @", c.Request.URL.Path, username)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Usernames can't contain @"})
		return true
	}
	return false
}

func passwordTooShort(c *gin.Context, password string) bool {
	if utf8.RuneCountInString(password) < minPasswordLength {
		log.Printf("[auth] %s: password too short", c.Request.URL.Path)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Password must be at least 6 characters"})
		return true
	}
	return false
}

type AuthResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type ChangePasswordRequest struct {
	OldPassword      string `json:"oldPassword"`
	NewPassword      string `json:"newPassword"`
	OldPasswordSnake string `json:"old_password,omitempty"`
	NewPasswordSnake string `json:"new_password,omitempty"`
}

// SignUp starts registration: if the username and email are free, it emails an OTP
// @Summary Register a new user
// @Description Check that the username and email are free, then email a 6-digit OTP. Send it to /auth/signup/verify to create the user.
// @Tags auth
// @Accept json
// @Produce json
// @Param signup body SignupRequest true "Signup details"
// @Success 201 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /auth/signup [post]
func SignUp(c *gin.Context) {
	var req SignupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[auth] signup: invalid request: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	if passwordTooShort(c, req.Password) {
		return
	}
	req.Username = normalizeUsername(req.Username)
	if badUsername(c, req.Username) {
		return
	}

	// Turn away a taken username or email now, not after the user has fetched the code
	var taken int64
	if err := database.DB.Model(&models.User{}).
		Where("lower(id) = ? OR email = ?", req.Username, req.Email).
		Count(&taken).Error; err != nil {
		log.Printf("[auth] signup %s: could not check username and email: %v", req.Username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not check username and email"})
		return
	}
	if taken > 0 {
		log.Printf("[auth] signup %s <%s>: username or email already taken", req.Username, req.Email)
		c.JSON(http.StatusConflict, gin.H{"error": "Username or Email already exists"})
		return
	}

	if err := GenerateOTP(req.Email); err != nil {
		log.Printf("SignUp: could not send OTP to %s: %v", req.Email, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not send OTP: " + err.Error()})
		return
	}
	log.Printf("[auth] signup %s <%s>: OTP emailed", req.Username, req.Email)
	c.JSON(http.StatusCreated, gin.H{"message": "OTP sent successfully"})
}

// VerifySignUp creates the user once the OTP that SignUp emailed checks out
// @Summary Verify signup OTP
// @Description Check the OTP emailed by /auth/signup, then create the user with username, email, and password
// @Tags auth
// @Accept json
// @Produce json
// @Param signup body VerifySignupRequest true "Signup details and OTP"
// @Success 201 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /auth/signup/verify [post]
func VerifySignUp(c *gin.Context) {
	var req VerifySignupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[auth] signup verify: invalid request: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	if passwordTooShort(c, req.Password) {
		return
	}
	req.Username = normalizeUsername(req.Username)
	if badUsername(c, req.Username) {
		return
	}

	ok, err := VerifyOTP(req.Email, req.OTP)
	if err != nil {
		log.Printf("VerifySignUp: could not verify OTP for %s: %v", req.Email, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not verify OTP: " + err.Error()})
		return
	}
	if !ok {
		log.Printf("[auth] signup verify %s <%s>: wrong or expired OTP", req.Username, req.Email)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired OTP"})
		return
	}

	hashedPassword, err := internal.HashPassword(req.Password)
	if err != nil {
		log.Printf("[auth] signup verify %s: could not hash password: %v", req.Username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not hash password"})
		return
	}

	user := models.User{
		ID:       req.Username,
		Email:    req.Email,
		Password: hashedPassword,
	} // create new object

	if err := database.DB.Create(&user).Error; err != nil {
		log.Printf("[auth] signup verify %s <%s>: could not create user: %v", req.Username, req.Email, err)
		c.JSON(http.StatusConflict, gin.H{"error": "Username or Email already exists"})
		return
	}

	log.Printf("[auth] signup %s <%s>: account created", user.ID, user.Email)
	c.JSON(http.StatusCreated, gin.H{"message": "User created successfully"})
}

// Login handles user authentication. The username field takes an email too:
// one shaped like an email is looked up by email, anything else by username.
// @Summary User login
// @Description Authenticate user (by username or email) and return JWT tokens
// @Tags auth
// @Accept json
// @Produce json
// @Param login body LoginRequest true "Login credentials"
// @Success 200 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /auth/login [post]
func Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[auth] login: invalid request: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	login := strings.TrimSpace(req.Username)
	query := database.DB.Where("lower(id) = ?", normalizeUsername(login))
	if emailPattern.MatchString(login) {
		query = database.DB.Where("lower(email) = lower(?)", login)
	}
	var user models.User
	if err := query.First(&user).Error; err != nil {
		log.Printf("[auth] login %q: user not found (%v)", req.Username, err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not found"})
		return
	}

	if !internal.CheckPasswordHash(req.Password, user.Password) {
		log.Printf("[auth] login %s: wrong password", user.ID)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid password"})
		return
	}

	tokens, err := internal.GenerateTokens(user.ID)
	if err != nil {
		log.Printf("[auth] login %s: could not generate tokens: %v", user.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not generate token"})
		return
	}

	// Set HttpOnly cookies for both tokens
	c.SetCookie("access_token", tokens.AccessToken, internal.AccessCookieMaxAge, "/", "", false, true)
	c.SetCookie("refresh_token", tokens.RefreshToken, internal.RefreshCookieMaxAge, "/", "", false, true)

	log.Printf("[auth] login %s: logged in", user.ID)
	c.JSON(http.StatusOK, gin.H{
		"message":  "Login successful",
		"token":    tokens,
		"username": user.ID, // as stored, whatever case it was typed in
	})
}

// CheckSignedIn returns 200 OK if the user is authenticated
// @Summary Check if user is signed in
// @Description Verify status of access token from cookie
// @Tags auth
// @Produce json
// @Success 200 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /auth/check [get]
func CheckSignedIn(c *gin.Context) {
	username, exists := c.Get("username")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not signed in"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"authenticated": true,
		"username":      username,
	})
}

// ChangePassword verifies the user's current password and updates it to a new one
// @Summary Change user password
// @Description Verify old password against the hashed password in the database and update to the new password
// @Tags auth
// @Accept json
// @Produce json
// @Param request body ChangePasswordRequest true "Old and new password"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /auth/change-password [post]
func ChangePassword(c *gin.Context) {
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[auth] change password: invalid request: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	if req.OldPassword == "" {
		req.OldPassword = req.OldPasswordSnake
	}
	if req.NewPassword == "" {
		req.NewPassword = req.NewPasswordSnake
	}

	if req.NewPassword == "" {
		log.Printf("[auth] change password: new password missing")
		c.JSON(http.StatusBadRequest, gin.H{"error": "Both oldPassword and newPassword are required"})
		return
	}
	if passwordTooShort(c, req.NewPassword) {
		return
	}

	// Extract and verify JWT from access_token cookie or Authorization header
	tokenString, err := c.Cookie("access_token")
	if err != nil || tokenString == "" {
		authHeader := c.GetHeader("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = strings.TrimPrefix(authHeader, "Bearer ")
		}
	}

	var username string
	if tokenString != "" {
		claims := &internal.Claims{}
		token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
			return []byte(os.Getenv("JWT_SECRET")), nil
		})
		if err == nil && token.Valid {
			username = claims.Username
		}
	}

	// If access token is missing or expired, try the refresh token JWT
	if username == "" {
		if refreshToken, err := c.Cookie("refresh_token"); err == nil && refreshToken != "" {
			refreshClaims := &internal.Claims{}
			token, err := jwt.ParseWithClaims(refreshToken, refreshClaims, func(token *jwt.Token) (interface{}, error) {
				return []byte(os.Getenv("JWT_REFRESH_SECRET")), nil
			})
			if err == nil && token.Valid {
				username = refreshClaims.Username
			}
		}
	}

	if username == "" {
		log.Printf("[auth] change password: not signed in (no valid access or refresh token)")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
		return
	}

	var user models.User
	if err := database.DB.Where("id = ?", username).First(&user).Error; err != nil {
		log.Printf("[auth] change password %s: user not found (%v)", username, err)
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	// Verify oldPassword against hashed password stored in the database. Someone
	// who signed up with Google, Apple or Facebook has none and sets their first.
	if user.Password != "" && !internal.CheckPasswordHash(req.OldPassword, user.Password) {
		log.Printf("[auth] change password %s: wrong old password", user.ID)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Incorrect old password"})
		return
	}

	// Only set new password if old password was correct
	hashedNewPassword, err := internal.HashPassword(req.NewPassword)
	if err != nil {
		log.Printf("[auth] change password %s: could not hash new password: %v", user.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not hash new password"})
		return
	}

	if err := database.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("password", hashedNewPassword).Error; err != nil {
		log.Printf("[auth] change password %s: could not update password: %v", user.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update password"})
		return
	}

	log.Printf("[auth] change password %s: password changed", user.ID)

	c.JSON(http.StatusOK, gin.H{"message": "Password changed successfully"})
}

func SignOut(c *gin.Context) {
	accessToken, _ := c.Cookie("access_token")
	if accessToken != "" {
		invalidateToken(accessToken)
	}

	// Clear the cookies by setting MaxAge to -1
	// Clear tokens => prevent username in c from being set too
	c.SetCookie("access_token", "", -1, "/", "", false, true)
	c.SetCookie("refresh_token", "", -1, "/", "", false, true)

	log.Printf("[auth] logout: signed out (had access token: %t)", accessToken != "")
	c.JSON(http.StatusOK, gin.H{
		"message": "Signed out successfully",
	})
}

// RefreshToken gives a new access token (2 hours, its cookie too) for a refresh
// token that hasn't expired. The apps call it every time they're opened, so the
// access token is renewed while the session lasts, as well as after a 401.
func RefreshToken(c *gin.Context) {
	refreshToken, err := c.Cookie("refresh_token")
	if err != nil || refreshToken == "" {
		log.Printf("[auth] refresh: no refresh token cookie")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Refresh token missing"})
		return
	}

	// Ours (signed with the refresh secret, HS256) and not past its expiry, which
	// it must have
	claims := &internal.Claims{}
	_, err = jwt.ParseWithClaims(refreshToken, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(os.Getenv("JWT_REFRESH_SECRET")), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if errors.Is(err, jwt.ErrTokenExpired) {
		log.Printf("[auth] refresh %s: refresh token expired at %s", claims.Username, claims.ExpiresAt.Format(time.RFC3339))
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Refresh token expired"})
		return
	}
	if err != nil {
		log.Printf("[auth] refresh: invalid refresh token: %v", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired refresh token"})
		return
	}

	// A deleted account's other sessions end here instead of living on
	var exists int64
	if err := database.DB.Model(&models.User{}).Where("id = ?", claims.Username).Count(&exists).Error; err != nil || exists == 0 {
		log.Printf("[auth] refresh %s: no such user (%v)", claims.Username, err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired refresh token"})
		return
	}

	accessToken, accessExp, err := internal.GenerateAccessToken(claims.Username)
	if err != nil {
		log.Printf("[auth] refresh %s: could not generate access token: %v", claims.Username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not generate access token"})
		return
	}
	c.SetCookie("access_token", accessToken, internal.AccessCookieMaxAge, "/", "", false, true)

	// Kept so signing out can expire it (invalidateToken)
	newToken := models.Token{
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		AccessExpiresAt:  accessExp,
		RefreshExpiresAt: claims.ExpiresAt.Time,
	}
	if err := database.DB.Create(&newToken).Error; err != nil {
		log.Printf("[auth] refresh %s: could not save token: %v", claims.Username, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save token to database"})
		return
	}

	log.Printf("[auth] refresh %s: new access token until %s (refresh token until %s)",
		claims.Username, accessExp.Format(time.RFC3339), claims.ExpiresAt.Format(time.RFC3339))
	c.JSON(http.StatusOK, gin.H{
		"access_token": accessToken,
		"expires_at":   accessExp,
	})
}

// make token expire
func invalidateToken(accessToken string) {
	err := database.DB.Model(&models.Token{}).Where("access_token = ?", accessToken).Updates(map[string]interface{}{
		"access_expires_at":  time.Now().UTC(),
		"refresh_expires_at": time.Now().UTC(),
	}).Error
	if err != nil {
		log.Printf("[auth] logout: could not expire token: %v", err)
	}
}
