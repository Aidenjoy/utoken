/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { z } from 'zod'

// ============================================================================
// Form Schemas
// ============================================================================

export const authSearchSchema = z.object({
  redirect: z.string().optional(),
  invite: z.string().optional(),
  email: z.string().optional(),
  token: z.string().optional(),
  reset: z.union([z.boolean(), z.string()]).optional(),
  forgot: z.boolean().optional(),
})

export const loginFormSchema = z.object({
  username: z.string().min(1, 'Please enter your username'),
  password: z.string().min(1, 'Please enter your password'),
})

export const registerFormSchema = z
  .object({
    username: z
      .string()
      .trim()
      .regex(
        /^(?=.*[\p{L}\p{N}])[\p{L}\p{N}._-]{3,32}$/u,
        'Use 3–32 letters, numbers, dots, underscores or hyphens, including at least one letter or number.'
      ),
    // 按 Unicode 码点计数，并额外限制 bcrypt 的 UTF-8 字节数。
    password: z
      .string()
      .min(1, 'Please enter your password')
      .refine(
        (value) =>
          value.trim().length > 0 && [...value].length >= PASSWORD_MIN_LENGTH,
        'Password must be at least 8 characters'
      )
      .refine(
        (value) => [...value].length <= PASSWORD_MAX_LENGTH,
        'Password must be at most 64 characters long'
      )
      .refine(
        (value) => new TextEncoder().encode(value).length <= 72,
        'Password must be at most 72 bytes in UTF-8.'
      ),
    confirmPassword: z.string().min(1, 'Please confirm your password'),
  })
  .refine((data) => data.password === data.confirmPassword, {
    message: "Passwords don't match.",
    path: ['confirmPassword'],
  })

// ============================================================================
// Validation Constants
// ============================================================================

export const PASSWORD_MIN_LENGTH = 8
export const PASSWORD_MAX_LENGTH = 64
