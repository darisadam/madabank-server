#!/bin/bash

# Configuration
BASE_URL="http://localhost:8080"
EMAIL="test_user_$(date +%s)@madabank.com"
PASSWORD="Password123!"

echo "🔹 Testing MadaBank API..."
echo "--------------------------------"

# 1. Register
echo "1️⃣  Registering new user ($EMAIL)..."
REGISTER_RESPONSE=$(curl -s -X POST "$BASE_URL/auth/register" \
  -H "Content-Type: application/json" \
  -d "{
    \"email\": \"$EMAIL\",
    \"password\": \"$PASSWORD\",
    \"first_name\": \"Test\",
    \"last_name\": \"User\"
  }")
echo "Response: $REGISTER_RESPONSE"
echo ""

# 2. Login (Root Path - Critical Fix Verification)
echo "2️⃣  Logging in (Testing /auth/login)..."
LOGIN_RESPONSE=$(curl -s -X POST "$BASE_URL/auth/login" \
  -H "Content-Type: application/json" \
  -d "{
    \"email\": \"$EMAIL\",
    \"password\": \"$PASSWORD\"
  }")

TOKEN=$(echo $LOGIN_RESPONSE | grep -o '"token":"[^"]*' | cut -d'"' -f4)

if [ -z "$TOKEN" ]; then
  echo "❌ Login Failed! No token received."
  echo "Response: $LOGIN_RESPONSE"
  exit 1
else
  echo "✅ Login Successful! Token received."
fi
echo ""

# 3. Create Account
echo "3️⃣  Creating Checking Account..."
ACCOUNT_RESPONSE=$(curl -s -X POST "$BASE_URL/api/v1/accounts" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "account_type": "checking",
    "currency": "IDR"
  }')
echo "Response: $ACCOUNT_RESPONSE"
echo ""

# 4. Get Accounts
echo "4️⃣  Listing Accounts..."
curl -s -X GET "$BASE_URL/api/v1/accounts" \
  -H "Authorization: Bearer $TOKEN"
echo ""
echo ""

# 5. Health Check
echo "5️⃣  Checking System Health..."
curl -s -X GET "$BASE_URL/health"
echo ""
echo ""

echo "--------------------------------"
echo "✅ Test Sequence Complete."
