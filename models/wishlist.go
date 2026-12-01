package models

import (
	"time"

	"github.com/google/uuid"
)

type Wishlist struct {
	GormModel
	Name         string     `json:"name" gorm:"not null"`
	Description  string     `json:"description"`
	Enabled      bool       `json:"enabled" gorm:"not null; default: true"`
	OwnerID      uuid.UUID  `json:"" gorm:"type:varchar(100);"`
	Owner        User       `json:"owner" gorm:"not null;"`
	Date         *time.Time `json:"date" gorm:"not null"`
	Expires      *bool      `json:"expires" gorm:"not null; default: true"`
	Claimable    *bool      `json:"claimable" gorm:"not null; default: false"`
	HideClaimers *bool      `json:"hide_claimers" gorm:"default: false"`
	Public       *bool      `json:"public" gorm:"not null; default: false"`
	PublicHash   uuid.UUID  `json:"public_hash" gorm:"type:varchar(100);"`
}

type WishlistCreationRequest struct {
	GormModel
	Name         string       `json:"name" sanitize:"trim,text"`
	Description  string       `json:"description" sanitize:"trim,text"`
	Date         *string      `json:"date" sanitize:"trim"`
	Expires      bool         `json:"expires"`
	Groups       *[]uuid.UUID `json:"groups"`
	Claimable    bool         `json:"claimable"`
	HideClaimers bool         `json:"hide_claimers"`
	Public       bool         `json:"public"`
}

type WishlistUpdateRequest struct {
	GormModel
	Name         string  `json:"name" sanitize:"trim,text"`
	Description  string  `json:"description" sanitize:"trim,text"`
	Date         *string `json:"date" sanitize:"trim"`
	Expires      bool    `json:"expires"`
	Claimable    bool    `json:"claimable"`
	HideClaimers bool    `json:"hide_claimers"`
	Public       bool    `json:"public"`
}

type WishlistUser struct {
	GormModel
	Name          string                       `json:"name"`
	Description   string                       `json:"description"`
	Enabled       bool                         `json:"enabled"`
	Owner         User                         `json:"owner"`
	Date          *time.Time                   `json:"date"`
	Expires       *bool                        `json:"expires"`
	Claimable     *bool                        `json:"claimable"`
	HideClaimers  *bool                        `json:"hide_claimers"`
	Public        *bool                        `json:"public" gorm:"not null; default: false"`
	PublicHash    uuid.UUID                    `json:"public_hash" gorm:"type:varchar(100);"`
	Members       []GroupUser                  `json:"members"`
	Wishes        []WishObject                 `json:"wishes"`
	Collaborators []WishlistCollaboratorObject `json:"collaborators"`
	Currency      string                       `json:"currency"`
	WishUpdatedAt time.Time                    `json:"wish_updated_at"`
}

type WishlistMembership struct {
	GormModel
	GroupID    uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Group      Group     `json:"group" gorm:"not null;"`
	Enabled    bool      `json:"enabled" gorm:"not null;default: true"`
	WishlistID uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Wishlist   Wishlist  `json:"wishlist" gorm:"not null;"`
}

type WishlistMembershipObject struct {
	GormModel
	Group    GroupUser    `json:"group"`
	Enabled  bool         `json:"enabled"`
	Wishlist WishlistUser `json:"wishlist"`
}

type WishlistMembershipCreationRequest struct {
	Groups []uuid.UUID `json:"groups"`
}

type WishlistCollaborator struct {
	GormModel
	UserID     uuid.UUID `json:"" gorm:"type:varchar(100);"`
	User       User      `json:"user" gorm:"not null;"`
	Enabled    bool      `json:"enabled" gorm:"not null;default: true"`
	WishlistID uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Wishlist   Wishlist  `json:"wishlist" gorm:"not null;"`
}

type WishlistCollaboratorObject struct {
	GormModel
	User       User      `json:"user"`
	Enabled    bool      `json:"enabled"`
	WishlistID uuid.UUID `json:"wishlist"`
}

type WishlistCollaboratorCreationRequest struct {
	Users []uuid.UUID `json:"users"`
}

type WishlistMembershipDeletionRequest struct {
	Group uuid.UUID `json:"group_id"`
}

type WishlistCollaboratorDeletionRequest struct {
	User uuid.UUID `json:"user_id"`
	// TakeOverWishes also makes the wishlist's owner the owner of the wishes
	// the collaborator added to it (see controllers.takeOverWish).
	TakeOverWishes bool `json:"take_over_wishes"`
}

// WishlistTransferRequest hands a wishlist to the user User.
type WishlistTransferRequest struct {
	User uuid.UUID `json:"user_id"`
}
