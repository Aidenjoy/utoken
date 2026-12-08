package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEncryptDecryptSecret 锁定冷库密码等敏感配置的加密契约：密文不含明文、
// 随机 nonce 使两次加密结果不同、密文损坏或密钥不匹配时解密必须报错。
func TestEncryptDecryptSecret(t *testing.T) {
	original := CryptoSecret
	CryptoSecret = "unit-test-crypto-secret"
	t.Cleanup(func() { CryptoSecret = original })

	plaintext := "p@ss:w?rd/特殊字符"
	ciphertext, err := EncryptSecret(plaintext)
	require.NoError(t, err)
	assert.NotEqual(t, plaintext, ciphertext)
	assert.False(t, strings.Contains(ciphertext, plaintext))

	decrypted, err := DecryptSecret(ciphertext)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted)

	again, err := EncryptSecret(plaintext)
	require.NoError(t, err)
	assert.NotEqual(t, ciphertext, again, "random nonce must make ciphertexts differ")

	empty, err := EncryptSecret("")
	require.NoError(t, err)
	emptyBack, err := DecryptSecret(empty)
	require.NoError(t, err)
	assert.Equal(t, "", emptyBack)

	tampered := ciphertext[:len(ciphertext)-2] + "00"
	_, err = DecryptSecret(tampered)
	assert.Error(t, err, "tampered ciphertext must fail authentication")

	_, err = DecryptSecret("not-hex")
	assert.Error(t, err)

	_, err = DecryptSecret("aabb")
	assert.Error(t, err, "ciphertext shorter than nonce must be rejected")

	CryptoSecret = "a-different-secret"
	_, err = DecryptSecret(ciphertext)
	assert.Error(t, err, "wrong key must not decrypt")
}
