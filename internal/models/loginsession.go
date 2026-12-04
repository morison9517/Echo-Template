// =============================================================================
// loginsession.go = 「今ログインしているブラウザ」の控えを置いておく表
//
//	使い方と理由は internal/middleware/loginsession.go。ここは置き場所の形だけ。
//	クロークの番号札と同じで、ブラウザには札(Token)を渡し、控えはこちらに残す。
//	ログアウトで控えを捨てると、同じ札を持って来ても通らない。
//
// =============================================================================
package models

import "time"

// LoginSession = ログイン1回分の控え。ブラウザ1つにつき1件。
type LoginSession struct {
	ID uint `gorm:"primaryKey" json:"id"`

	// OnDelete:CASCADE = ユーザーが消えたら控えも一緒に消す。
	UserID uint  `gorm:"index;not null" json:"user_id"`
	User   *User `gorm:"constraint:OnDelete:CASCADE" json:"-"`

	// 番号札。推測できない乱数。
	// json:"-" = 札は秘密なので、JSONには絶対に含めない。
	Token string `gorm:"size:64;uniqueIndex;not null" json:"-"`

	// ログインした時刻。古すぎる控えは使わせない。
	CreatedAt time.Time `json:"created_at"`
}

// TableName = この設計図が対応する表の名前。
func (LoginSession) TableName() string {
	return "login_sessions"
}
