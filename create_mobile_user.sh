#!/bin/bash

# Configuration
BASE_URL="http://localhost:3000"
TIMESTAMP=$(date +%s)
EMAIL="mobile_test_${TIMESTAMP}@madabank.com"
PASSWORD="Password123!"
FIRST_NAME="Mobile"
LAST_NAME="Tester"

echo "📱 Creating Mobile Test User..."
echo "--------------------------------"

# 1. Register
echo "1️⃣  Registering user..."
REGISTER_RESPONSE=$(curl -s -X POST "$BASE_URL/auth/register" \
  -H "Content-Type: application/json" \
  -d "{
    \"email\": \"$EMAIL\",
    \"password\": \"$PASSWORD\",
    \"first_name\": \"$FIRST_NAME\",
    \"last_name\": \"$LAST_NAME\"
  }")

# Check if registration was successful or user already exists
if echo "$REGISTER_RESPONSE" | grep -q "user with this email already exists"; then
  echo "⚠️  User already exists. Proceeding to login."
else
  echo "✅ User Registered: $REGISTER_RESPONSE"
fi
echo ""

# 2. Login to get Token
echo "2️⃣  Logging in..."
LOGIN_RESPONSE=$(curl -s -X POST "$BASE_URL/auth/login" \
  -H "Content-Type: application/json" \
  -d "{
    \"email\": \"$EMAIL\",
    \"password\": \"$PASSWORD\"
  }")

TOKEN=$(echo $LOGIN_RESPONSE | grep -o '"token":"[^"]*' | cut -d'"' -f4)

if [ -z "$TOKEN" ]; then
  echo "❌ Login Failed!"
  echo "Response: $LOGIN_RESPONSE"
  exit 1
else
  echo "✅ Login Successful!"
fi
echo ""

# 4. List Accounts
echo "3️⃣  Listing Accounts..."
ACCOUNTS_RESPONSE=$(curl -s -X GET "$BASE_URL/api/v1/accounts" \
  -H "Authorization: Bearer $TOKEN")
echo "Response: $ACCOUNTS_RESPONSE"
echo ""

# 5. List Cards
echo "4️⃣  Listing Cards..."
# Extract account ID from accounts response involves parsing JSON (simple grep/cut here for MVP)
# Assuming first account is checking
ACCOUNT_ID=$(echo $ACCOUNTS_RESPONSE | grep -o '"id":"[^"]*' | head -1 | cut -d'"' -f4)

if [ -n "$ACCOUNT_ID" ]; then
    CARDS_RESPONSE=$(curl -s -X GET "$BASE_URL/api/v1/cards?account_id=$ACCOUNT_ID" \
      -H "Authorization: Bearer $TOKEN")
    echo "Response: $CARDS_RESPONSE"
else
    echo "⚠️  Could not find Account ID to list cards."
fi
echo ""

# 6. Request OTP (Forgot Password Test)
echo "5️⃣  Testing OTP Generation (Forgot Password)..."
OTP_RESPONSE=$(curl -s -X POST "$BASE_URL/auth/forgot-password" \
  -H "Content-Type: application/json" \
  -d "{ \"email\": \"$EMAIL\" }")
echo "Response: $OTP_RESPONSE"
echo ""

# Display Credentials
echo "--------------------------------"
echo "🎉 Test User Ready for Mobile Team"
echo "📧 Email:    $EMAIL"
echo "🔑 Password: $PASSWORD"
echo "🎟️ Token:    ${TOKEN:0:20}..."
echo "--------------------------------"
