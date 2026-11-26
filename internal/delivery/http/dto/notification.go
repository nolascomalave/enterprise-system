package dto

import "time"

type NotificationResponse struct {
	ID           string     `json:"id"`
	Type         string     `json:"type"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	ResourceType string     `json:"resource_type,omitempty"`
	ResourceID   *string    `json:"resource_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	IsRead       bool       `json:"is_read"`
	ReadAt       *time.Time `json:"read_at,omitempty"`
}

type NotificationListMeta struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

type NotificationListEnvelope struct {
	Data []NotificationResponse `json:"data"`
	Meta NotificationListMeta   `json:"meta"`
}
