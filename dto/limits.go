package dto

// MaxImageN caps the image generation count accepted from a client request.
// The bound is enforced at request validation, before any external model call.
const MaxImageN = 128

// MaxTaskDurationSeconds caps user-supplied video duration before it reaches an external model service.
const MaxTaskDurationSeconds = 3600
