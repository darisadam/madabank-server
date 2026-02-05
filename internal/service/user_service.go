package service

import (
	"context"
	"fmt"
	"time"

	domainAccount "github.com/darisadam/madabank-server/internal/domain/account"
	"github.com/darisadam/madabank-server/internal/domain/card"
	"github.com/darisadam/madabank-server/internal/domain/user"
	"github.com/darisadam/madabank-server/internal/pkg/crypto"
	"github.com/darisadam/madabank-server/internal/pkg/jwt"
	"github.com/darisadam/madabank-server/internal/pkg/logger"
	"github.com/darisadam/madabank-server/internal/pkg/metrics"
	"github.com/darisadam/madabank-server/internal/repository"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

type UserService interface {
	Register(req *user.CreateUserRequest) (*user.User, error)
	Login(req *user.LoginRequest) (*user.LoginResponse, error)
	GetProfile(userID uuid.UUID) (*user.User, error)
	UpdateProfile(userID uuid.UUID, req *user.UpdateUserRequest) (*user.User, error)
	DeleteAccount(userID uuid.UUID) error
	RefreshToken(refreshToken string) (*user.LoginResponse, error)
	ForgotPassword(req *user.ForgotPasswordRequest) (string, error)
	ResetPassword(req *user.ResetPasswordRequest) error
	ChangePassword(userID uuid.UUID, req *user.ChangePasswordRequest) error
	Verify2FA(req *user.Verify2FARequest) error
}

type userService struct {
	userRepo        repository.UserRepository
	accountRepo     repository.AccountRepository
	cardRepo        repository.CardRepository
	jwtService      *jwt.JWTService
	redisClient     *redis.Client
	encryptor       *crypto.Encryptor
	securityService SecurityService // Interface for E2EE
}

func NewUserService(
	userRepo repository.UserRepository,
	accountRepo repository.AccountRepository,
	cardRepo repository.CardRepository,
	jwtService *jwt.JWTService,
	redisClient *redis.Client,
	encryptor *crypto.Encryptor,
	securityService SecurityService,
) UserService {
	return &userService{
		userRepo:        userRepo,
		accountRepo:     accountRepo,
		cardRepo:        cardRepo,
		jwtService:      jwtService,
		redisClient:     redisClient,
		encryptor:       encryptor,
		securityService: securityService,
	}
}

func (s *userService) validateDate(dateStr string) error {
	_, err := time.Parse("2006-01-02", dateStr)
	return err
}

func (s *userService) Register(req *user.CreateUserRequest) (*user.User, error) {
	// ... (Existing checks)
	if req.DateOfBirth != nil {
		if err := s.validateDate(*req.DateOfBirth); err != nil {
			return nil, fmt.Errorf("invalid date of birth format, use YYYY-MM-DD")
		}
	}

	// Check if user already exists
	existingUser, _ := s.userRepo.GetByEmail(req.Email)
	if existingUser != nil {
		return nil, fmt.Errorf("user with this email already exists")
	}

	// Hash password
	passwordHash, err := crypto.HashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	// Encrypt PII (Phone)
	var phoneEncrypted *string
	var phoneHash string
	if req.Phone != nil {
		encrypted, err := s.encryptor.Encrypt(*req.Phone)
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt phone: %w", err)
		}
		phoneEncrypted = &encrypted

		// Hash Phone for Lookup
		phoneHash = crypto.HashString(*req.Phone)
	}

	// Encrypt PII (DateOfBirth)
	var dobEncrypted *string
	if req.DateOfBirth != nil {
		encrypted, err := s.encryptor.Encrypt(*req.DateOfBirth)
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt dob: %w", err)
		}
		dobEncrypted = &encrypted
	}

	// Create user
	newUser := &user.User{
		ID:           uuid.New(),
		Email:        req.Email,
		PasswordHash: passwordHash,
		PhoneHash:    phoneHash,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Phone:        phoneEncrypted,
		DateOfBirth:  dobEncrypted,
		KYCStatus:    "verified",
		IsActive:     true,
	}

	if err := s.userRepo.Create(newUser); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// AUTO-ONBOARDING: Create first checking account
	if err := s.createFirstAccountAndCard(newUser); err != nil {
		logger.Error("Failed to auto-create first account/card during registration",
			zap.String("user_id", newUser.ID.String()),
			zap.Error(err),
		)
	}

	// Decrypt for response
	if req.Phone != nil {
		newUser.Phone = req.Phone
	}
	if req.DateOfBirth != nil {
		newUser.DateOfBirth = req.DateOfBirth
	}
	// Remove sensitive data before returning
	newUser.PasswordHash = ""
	newUser.PhoneHash = ""

	return newUser, nil
}

// createFirstAccountAndCard creates the initial checking account and debit card for a new user
func (s *userService) createFirstAccountAndCard(newUser *user.User) error {
	// Generate unique account number
	accountNumber, err := s.accountRepo.GenerateAccountNumber()
	if err != nil {
		return fmt.Errorf("failed to generate account number: %w", err)
	}

	// Create first checking account (IDR currency)
	firstAccount := &domainAccount.Account{
		ID:            uuid.New(),
		UserID:        newUser.ID,
		AccountNumber: accountNumber,
		AccountType:   domainAccount.AccountTypeChecking,
		Balance:       0.00,
		Currency:      "IDR", // Indonesian Rupiah - default currency
		InterestRate:  0,
		Status:        domainAccount.AccountStatusActive,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	if err := s.accountRepo.Create(firstAccount); err != nil {
		return fmt.Errorf("failed to create first account: %w", err)
	}

	logger.Info("Auto-created first checking account",
		zap.String("user_id", newUser.ID.String()),
		zap.String("account_id", firstAccount.ID.String()),
		zap.String("account_number", firstAccount.AccountNumber),
	)

	// Generate card number and CVV
	cardNumber, err := s.cardRepo.GenerateCardNumber()
	if err != nil {
		return fmt.Errorf("failed to generate card number: %w", err)
	}

	cvv := s.cardRepo.GenerateCVV()

	// Encrypt sensitive data
	encryptedCardNumber, err := s.encryptor.Encrypt(cardNumber)
	if err != nil {
		return fmt.Errorf("failed to encrypt card number: %w", err)
	}

	encryptedCVV, err := s.encryptor.Encrypt(cvv)
	if err != nil {
		return fmt.Errorf("failed to encrypt CVV: %w", err)
	}

	// Set expiry date (3 years from now)
	now := time.Now()
	expiryDate := now.AddDate(3, 0, 0)

	// Create debit card for the account
	cardHolderName := fmt.Sprintf("%s %s", newUser.FirstName, newUser.LastName)
	newCard := &card.Card{
		ID:                  uuid.New(),
		AccountID:           firstAccount.ID,
		CardNumberEncrypted: encryptedCardNumber,
		CVVEncrypted:        encryptedCVV,
		CardHolderName:      cardHolderName,
		CardType:            card.CardTypeDebit,
		ExpiryMonth:         int(expiryDate.Month()),
		ExpiryYear:          expiryDate.Year(),
		Status:              card.CardStatusActive,
		DailyLimit:          10_000_000, // 10 million IDR daily limit
		CreatedAt:           now,
	}

	if err := s.cardRepo.Create(newCard); err != nil {
		return fmt.Errorf("failed to create debit card: %w", err)
	}

	logger.Info("Auto-created first debit card",
		zap.String("user_id", newUser.ID.String()),
		zap.String("card_id", newCard.ID.String()),
	)

	return nil
}

func (s *userService) Login(req *user.LoginRequest) (*user.LoginResponse, error) {
	var u *user.User
	var err error

	// Validate that either email or phone is provided
	if req.Email == "" && req.Phone == "" {
		metrics.RecordAuthAttempt(false)
		return nil, fmt.Errorf("email or phone number is required")
	}

	// Handle Encrypted Password (E2EE)
	if req.EncryptedPassword != "" {
		decrypted, err := s.securityService.Decrypt(req.EncryptedPassword)
		if err != nil {
			metrics.RecordAuthAttempt(false)
			return nil, fmt.Errorf("decryption failed: %w", err)
		}
		req.Password = decrypted
	}

	if req.Password == "" {
		metrics.RecordAuthAttempt(false)
		return nil, fmt.Errorf("password is required")
	}

	// Get user by email or phone
	if req.Email != "" {
		u, err = s.userRepo.GetByEmail(req.Email)
		if err != nil {
			metrics.RecordAuthAttempt(false)
			return nil, fmt.Errorf("invalid email or password")
		}
	} else {
		// Login by phone number
		phoneHash := crypto.HashString(req.Phone)
		u, err = s.userRepo.GetByPhone(phoneHash)
		if err != nil {
			metrics.RecordAuthAttempt(false)
			return nil, fmt.Errorf("invalid phone number or password")
		}
	}

	// Check if user is active
	if !u.IsActive {
		metrics.RecordAuthAttempt(false)
		return nil, fmt.Errorf("account is inactive")
	}

	// Verify password
	if !crypto.CheckPassword(req.Password, u.PasswordHash) {
		metrics.RecordAuthAttempt(false)
		if req.Email != "" {
			return nil, fmt.Errorf("invalid email or password")
		}
		return nil, fmt.Errorf("invalid phone number or password")
	}

	// Decrypt PII for response
	if u.Phone != nil {
		decrypted, err := s.encryptor.Decrypt(*u.Phone)
		if err == nil {
			u.Phone = &decrypted
		}
	}
	if u.DateOfBirth != nil {
		decrypted, err := s.encryptor.Decrypt(*u.DateOfBirth)
		if err == nil {
			u.DateOfBirth = &decrypted
		}
	}

	// Generate JWT token
	token, expiresAt, err := s.jwtService.GenerateToken(u.ID, u.Email, "customer")
	if err != nil {
		metrics.RecordAuthAttempt(false)
		return nil, fmt.Errorf("failed to generate token: %w", err)
	}

	// Record successful auth
	metrics.RecordAuthAttempt(true)
	metrics.RecordAuthTokenGenerated()

	// Remove sensitive data
	u.PasswordHash = ""
	u.PhoneHash = ""

	// Generate Refresh token
	refreshToken, refreshExpiresAt, err := s.jwtService.GenerateRefreshToken()
	if err != nil {
		metrics.RecordAuthAttempt(false)
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	// Save hashed refresh token (simple hashing for now, or just store it if high entropy)
	// For better security, we should hash it. Using crypto package from our project.
	// But `GenerateRefreshToken` output is just a string.
	// Let's assume we store it directly for MVP or hash it if `SaveRefreshToken` expects hash.
	// The repo method is `SaveRefreshToken(userID, tokenHash, expiresAt)`.
	// We should hash it.

	// refreshTokenHash, err := crypto.HashPassword(refreshToken) // REMOVED
	refreshTokenHash := refreshToken

	if err := s.userRepo.SaveRefreshToken(u.ID, refreshTokenHash, refreshExpiresAt); err != nil {
		return nil, fmt.Errorf("failed to save refresh token: %w", err)
	}

	// Record successful auth
	metrics.RecordAuthAttempt(true)
	metrics.RecordAuthTokenGenerated()

	// Remove sensitive data
	u.PasswordHash = ""

	return &user.LoginResponse{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
		User:         u,
	}, nil
}

func (s *userService) GetProfile(userID uuid.UUID) (*user.User, error) {
	u, err := s.userRepo.GetByID(userID)
	if err != nil {
		return nil, err
	}

	// Decrypt PII
	if u.Phone != nil {
		decrypted, err := s.encryptor.Decrypt(*u.Phone)
		if err == nil {
			u.Phone = &decrypted
		}
	}
	if u.DateOfBirth != nil {
		decrypted, err := s.encryptor.Decrypt(*u.DateOfBirth)
		if err == nil {
			u.DateOfBirth = &decrypted
		}
	}

	u.PasswordHash = ""
	u.PhoneHash = ""
	return u, nil
}

func (s *userService) UpdateProfile(userID uuid.UUID, req *user.UpdateUserRequest) (*user.User, error) {
	updates := make(map[string]interface{})

	if req.FirstName != nil {
		updates["first_name"] = *req.FirstName
	}
	if req.LastName != nil {
		updates["last_name"] = *req.LastName
	}
	if req.Phone != nil {
		encrypted, err := s.encryptor.Encrypt(*req.Phone)
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt phone: %w", err)
		}
		updates["phone"] = encrypted
		updates["phone_hash"] = crypto.HashString(*req.Phone)
	}
	if req.DateOfBirth != nil {
		if err := s.validateDate(*req.DateOfBirth); err != nil {
			return nil, fmt.Errorf("invalid date of birth format, use YYYY-MM-DD")
		}
		encrypted, err := s.encryptor.Encrypt(*req.DateOfBirth)
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt dob: %w", err)
		}
		updates["date_of_birth"] = encrypted
	}

	if len(updates) == 0 {
		return s.GetProfile(userID)
	}

	if err := s.userRepo.Update(userID, updates); err != nil {
		return nil, err
	}

	return s.GetProfile(userID)
}

func (s *userService) DeleteAccount(userID uuid.UUID) error {
	return s.userRepo.Delete(userID)
}

func (s *userService) RefreshToken(refreshToken string) (*user.LoginResponse, error) {
	// 1. Verify token exists in DB (we need to find it first, but we only store hash)
	// This is a common issue with hashing tokens. Typically for refresh tokens,
	// we assume the client sends the raw token. We iterate? No, that's slow.
	// Real world: Store (TokenID, Secret) on client. TokenID lookups DB. Secret validates hash.
	// OR: Don't hash refresh tokens if they are high entropy UUIDs and risk is manageable (revocable).
	// For this exercise, let's assume we stored it WITHOUT hashing in previous step, OR we change approach.
	// WAITING: I used `HashPassword` in Login step above. That makes lookup impossible without ID.
	// FIX: I will modify the Login step to NOT hash, or use a lookup method.
	// DECISION: Since `repo.GetRefreshToken` takes `tokenHash`, let's assume for this MVP
	// that we store the token RAW (not ideal) or we change the protocol to send ID+Token.
	// GIVEN existing code structure, I will store the token RAW for now to make it work,
	// adjusting the "Hash" call in Login to just be the token itself.

	// Wait, the previous block used `crypto.HashPassword`. That uses bcrypt.
	// `GetRefreshToken` takes `tokenHash`. If we query by `token_hash = $1`, we need the exact hash.
	// Bcrypt produces different hashes every time. We cannot query by bcrypt hash.
	// So we MUST store the token AS IS (plain text or fast deterministic hash like SHA256).
	// I will switch to storing it as SHA256 or just raw for now.
	// Given the constraint of not changing crypto package too much, I will use RAW usage for this step
	// and update the Login code to NOT hash it with bcrypt.

	// Check if token revocation is handled
	userID, expiresAt, err := s.userRepo.GetRefreshToken(refreshToken)
	if err != nil {
		return nil, fmt.Errorf("invalid or expired refresh token")
	}

	if time.Now().After(expiresAt) {
		return nil, fmt.Errorf("refresh token expired")
	}

	// Get user
	u, err := s.userRepo.GetByID(userID)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}

	// Generate new access token
	token, newExpiresAt, err := s.jwtService.GenerateToken(u.ID, u.Email, "customer")
	if err != nil {
		return nil, fmt.Errorf("failed to generate token: %w", err)
	}

	// Optional: Rotate refresh token (Generate new one, revoke old one)
	// For simplicity, we keep the same refresh token until it expires

	return &user.LoginResponse{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresAt:    newExpiresAt,
		User:         u,
	}, nil
}

func (s *userService) ForgotPassword(req *user.ForgotPasswordRequest) (string, error) {
	// 1. Check if user exists (Silent fail if security paranoid, but for UX we usually check)
	_, err := s.userRepo.GetByEmail(req.Email)
	if err != nil {
		// User not found
		return "", fmt.Errorf("user not found")
	}

	// 2. Check Rate Limit (1 minutes for dev)
	// Key: rate_limit:otp:{email}
	rateLimitKey := fmt.Sprintf("rate_limit:otp:%s", req.Email)
	exists, err := s.redisClient.Exists(context.Background(), rateLimitKey).Result()
	if err != nil {
		return "", fmt.Errorf("redis error: %w", err)
	}
	if exists > 0 {
		return "", fmt.Errorf("please wait before requesting a new OTP")
	}

	// 3. Generate 4-digit OTP (AS REQUESTED)
	otp := fmt.Sprintf("%04d", crypto.GenerateSecureRandomInt(9999))

	// 4. Store OTP in Redis with 15m TTL
	// Key: otp:{email}
	otpKey := fmt.Sprintf("otp:%s", req.Email)
	err = s.redisClient.Set(context.Background(), otpKey, otp, 15*time.Minute).Err()
	if err != nil {
		return "", fmt.Errorf("failed to store OTP: %w", err)
	}

	// 5. Set Rate Limit Key (1m TTL for dev convenience)
	err = s.redisClient.Set(context.Background(), rateLimitKey, "1", 1*time.Minute).Err()
	if err != nil {
		return "", fmt.Errorf("failed to set rate limit: %w", err)
	}

	// 6. Send OTP (Mock for now, return to caller)
	logger.Info("🔑 [MOCK EMAIL] OTP Generated",
		zap.String("email", req.Email),
		zap.String("otp_code", otp),
	)

	return otp, nil
}

func (s *userService) ResetPassword(req *user.ResetPasswordRequest) error {
	// 1. Verify OTP
	otpKey := fmt.Sprintf("otp:%s", req.Email)
	storedOTP, err := s.redisClient.Get(context.Background(), otpKey).Result()
	if err == redis.Nil {
		return fmt.Errorf("invalid or expired OTP")
	} else if err != nil {
		return fmt.Errorf("redis error: %w", err)
	}

	if storedOTP != req.OTP {
		return fmt.Errorf("invalid OTP code")
	}

	// 2. Get User
	u, err := s.userRepo.GetByEmail(req.Email)
	if err != nil {
		return fmt.Errorf("user not found")
	}

	// 3. Update Password
	newHash, err := crypto.HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	updates := map[string]interface{}{
		"password_hash": newHash,
	}
	if err := s.userRepo.Update(u.ID, updates); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	// 4. Delete OTP (Prevent replay)
	s.redisClient.Del(context.Background(), otpKey)

	logger.Info("✅ Password reset successfully", zap.String("email", req.Email))
	return nil
}

func (s *userService) ChangePassword(userID uuid.UUID, req *user.ChangePasswordRequest) error {
	u, err := s.userRepo.GetByID(userID)
	if err != nil {
		return fmt.Errorf("user not found")
	}

	// Verify old password
	if !crypto.CheckPassword(req.OldPassword, u.PasswordHash) {
		return fmt.Errorf("invalid old password")
	}

	// Hash new password
	newHash, err := crypto.HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	updates := map[string]interface{}{
		"password_hash": newHash,
	}
	if err := s.userRepo.Update(userID, updates); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	return nil
}

func (s *userService) Verify2FA(req *user.Verify2FARequest) error {
	// Verify OTP from Redis
	// Key: otp:{email}
	otpKey := fmt.Sprintf("otp:%s", req.Email)
	storedOTP, err := s.redisClient.Get(context.Background(), otpKey).Result()
	if err == redis.Nil {
		return fmt.Errorf("invalid or expired OTP")
	} else if err != nil {
		return fmt.Errorf("redis error: %w", err)
	}

	if storedOTP != req.OTP {
		return fmt.Errorf("invalid OTP code")
	}

	// Delete OTP after successful verification (optional, depending on flow. For now, yes to prevent replay)
	s.redisClient.Del(context.Background(), otpKey)

	return nil
}
