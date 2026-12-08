import { z } from 'zod'

// Mirrors AuthController.Login rules: required|email|max_len:254, required|max_len:1024
export const loginSchema = z.object({
  email: z.email('Enter a valid email address.').max(254),
  password: z.string().min(1, 'Enter your password.').max(1024),
})

export type LoginInput = z.infer<typeof loginSchema>
