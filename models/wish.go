package models

import "github.com/google/uuid"

type Wish struct {
	GormModel
	Name       string     `json:"name" gorm:"not null"`
	Note       string     `json:"note"`
	Price      *float64   `json:"price" gorm:"default: null"`
	Enabled    bool       `json:"enabled" gorm:"not null; default: true"`
	OwnerID    uuid.UUID  `json:"" gorm:"type:varchar(100);"`
	Owner      User       `json:"owner" gorm:"not null;"`
	URL        string     `json:"url"`
	WishlistID uuid.UUID  `json:"" gorm:"type:varchar(100);"`
	Wishlist   Wishlist   `json:"wishlist" gorm:"not null;"`
	CategoryID *uuid.UUID `json:"" gorm:"type:varchar(100);default:null"`
}

// WishlistWish places a wish on a wishlist, so one wish can be shown on
// several of its owner's lists while sharing one claim (#183). The category
// lives here rather than on the wish because a WishCategory belongs to a
// single wishlist. The wishes table's wishlist_id and category_id columns
// still mirror the wish's first placement, so an older version can run
// against the same database. In memory, a Wish read through a wishlist
// (database.GetWishesFromWishlist, database.GetWishOnWishlist) carries that
// wishlist's placement in WishlistID and CategoryID instead.
// Placements are removed with a hard delete: the unique index would otherwise
// keep a soft-deleted row from ever being placed on that list again.
type WishlistWish struct {
	GormModel
	WishlistID uuid.UUID  `json:"wishlist_id" gorm:"type:varchar(100);not null;uniqueIndex:idx_wishlist_wishes_placement"`
	WishID     uuid.UUID  `json:"wish_id" gorm:"type:varchar(100);not null;uniqueIndex:idx_wishlist_wishes_placement;index"`
	CategoryID *uuid.UUID `json:"category_id" gorm:"type:varchar(100);default:null"`
}

type WishCreationRequest struct {
	Name         string     `json:"name" sanitize:"trim,text"`
	Note         string     `json:"note" sanitize:"trim,text"`
	Price        *float64   `json:"price"`
	URL          string     `json:"url" sanitize:"trim,text"`
	Image        string     `json:"image_data" sanitize:"none"`
	CategoryID   *uuid.UUID `json:"category_id"`
	CategoryName string     `json:"category_name" sanitize:"trim,text"`
	// AlsoWishlistIDs are other wishlists of the same owner to show the new
	// wish on, with no category there.
	AlsoWishlistIDs []uuid.UUID `json:"also_wishlist_ids"`
}

type WishUpdateRequest struct {
	Name         string     `json:"name" sanitize:"trim,text"`
	Note         string     `json:"note" sanitize:"trim,text"`
	Price        *float64   `json:"price"`
	URL          string     `json:"url" sanitize:"trim,text"`
	Image        string     `json:"image_data" sanitize:"none"`
	ImageDelete  bool       `json:"image_delete"`
	CategoryID   *uuid.UUID `json:"category_id"`
	CategoryName string     `json:"category_name" sanitize:"trim,text"`
}

type WishObject struct {
	GormModel
	Name            string                       `json:"name"`
	Note            string                       `json:"note"`
	Price           *float64                     `json:"price"`
	Enabled         bool                         `json:"enabled"`
	Owner           User                         `json:"owner_id"`
	WishlistOwner   User                         `json:"wishlist_owner"`
	Collaborators   []WishlistCollaboratorObject `json:"collaborators"`
	URL             string                       `json:"url"`
	Image           bool                         `json:"image"`
	WishlistID      uuid.UUID                    `json:"wishlist_id"`
	WishClaim       []WishClaimObject            `json:"wishclaim"`
	WishClaimable   bool                         `json:"wish_claimable"`
	Currency        string                       `json:"currency"`
	CurrencyPadding bool                         `json:"currency_padding"`
	CurrencyLeft    bool                         `json:"currency_left"`
	Category        *WishCategoryObject          `json:"category"`
	// Wishlists, WishlistCount and EditableEverywhere are only filled in for
	// someone who may change the wish on the wishlist it is shown on: anyone
	// else mustn't learn which other lists its owner keeps. Wishlists holds
	// the lists among them the viewer can see; WishlistCount counts them all.
	Wishlists          []WishlistMinimal `json:"wishlists"`
	WishlistCount      int               `json:"wishlist_count"`
	EditableEverywhere bool              `json:"editable_everywhere"`
}

type WishlistMinimal struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// WishPlacementObject is a wishlist a wish is on, or could be put on, as
// the "show on wishlists" picker lists it.
type WishPlacementObject struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Placed  bool      `json:"placed"`
	CanEdit bool      `json:"can_edit"`
}

// WishCategory groups similar wishes within a single wishlist so they can be
// collapsed/expanded together. A wish belongs to zero or one category via
// Wish.CategoryID. It is intentionally distinct from models.Group, which
// governs wishlist sharing, not wish grouping.
type WishCategory struct {
	GormModel
	Name       string    `json:"name" gorm:"not null"`
	WishlistID uuid.UUID `json:"" gorm:"type:varchar(100);"`
	OwnerID    uuid.UUID `json:"" gorm:"type:varchar(100);"`
	SortOrder  int       `json:"sort_order" gorm:"not null;default:0"`
	Enabled    bool      `json:"enabled" gorm:"not null;default:true"`
}

type WishCategoryObject struct {
	GormModel
	Name       string    `json:"name"`
	WishlistID uuid.UUID `json:"wishlist_id"`
	SortOrder  int       `json:"sort_order"`
}

type WishClaim struct {
	GormModel
	WishID  uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Wish    Wish      `json:"wish" gorm:"not null;"`
	UserID  uuid.UUID `json:"" gorm:"type:varchar(100);"`
	User    User      `json:"user" gorm:"not null;"`
	Enabled bool      `json:"enabled" gorm:"not null;default: true"`
}

type WishClaimObject struct {
	GormModel
	Wish    uuid.UUID   `json:"wish_id"`
	User    UserMinimal `json:"user"`
	Enabled bool        `json:"enabled"`
}

type WishClaimCreationRequest struct {
	WishlistID *uuid.UUID `json:"wishlist_id"`
}
