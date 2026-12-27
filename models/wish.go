package models

import (
	"time"

	"github.com/google/uuid"
)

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
	// Quantity is how many of the wish its owner wants: live claims may
	// cover that many units between them (#181).
	Quantity int `json:"quantity" gorm:"not null;default:1"`
	// ClaimVersion is bumped first by every write to the wish's claims, so
	// the write holds the wish's row lock (Postgres, MySQL) or the database's
	// write lock (SQLite) while it counts the units already claimed. Its
	// value means nothing.
	ClaimVersion int `json:"-" gorm:"not null;default:0"`
	// ReceivedAt is when the wish was marked as received (#8), or nil. A
	// received wish is also disabled, which takes it off every list like a
	// deleted one; it lives on on the "Received gifts" page alone.
	ReceivedAt *time.Time `json:"-" gorm:"default:null"`
	// ReceivedFromID is set on a received wish that is only some of another
	// one its owner wanted several of: the rest stay on the lists as that
	// wish, which putting this one back adds to again.
	ReceivedFromID *uuid.UUID `json:"-" gorm:"type:varchar(100);default:null"`
}

// WishlistWish places a wish on a wishlist, so one wish can be shown on
// several lists its owner owns or collaborates on while sharing one claim
// (#183). The category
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
	// Quantity is how many of the wish its owner wants; left out, it is 1.
	Quantity *int `json:"quantity"`
	// AlsoWishlistIDs are other wishlists the caller owns or collaborates on
	// to show the new wish on, with no category there.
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
	// Quantity is how many of the wish its owner wants; left out, it stays
	// as it is.
	Quantity *int `json:"quantity"`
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
	// Quantity is how many of the wish its owner wants, and ClaimedQuantity
	// how many of them live claims cover. ClaimedQuantity is 0 for anyone who
	// may change the wish, who never learns about its claims.
	Quantity        int `json:"quantity"`
	ClaimedQuantity int `json:"claimed_quantity"`
	// Wishlists, WishlistCount and EditableEverywhere are only filled in for
	// someone who may change the wish on the wishlist it is shown on: anyone
	// else mustn't learn which other lists its owner keeps. Wishlists holds
	// the lists among them the viewer can see; WishlistCount counts them all.
	Wishlists          []WishlistMinimal `json:"wishlists"`
	WishlistCount      int               `json:"wishlist_count"`
	EditableEverywhere bool              `json:"editable_everywhere"`
	// Occasion is one of the WishOccasion values, for someone who may change
	// the wish on all its wishlists, and empty for anyone else.
	Occasion string `json:"occasion"`
}

// Where a wish stands against the dates of all the wishlists it is on, which
// decides what saying it was received or is still wanted may do to someone
// about to give it. It says nothing about claims.
const (
	// WishOccasionComing is a wish on a list whose date is still to come.
	WishOccasionComing = "coming"
	// WishOccasionPast is one on a list past its date, with none to come.
	WishOccasionPast = "past"
	// WishOccasionNone is one whose lists have no date.
	WishOccasionNone = "none"
)

type WishlistMinimal struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// WishPlacementObject is a wishlist a wish is on, or could be put on, as
// the "show on wishlists" picker lists it: one the wish's owner owns or
// collaborates on.
type WishPlacementObject struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Placed  bool      `json:"placed"`
	CanEdit bool      `json:"can_edit"`
	// Expired is set for a wishlist past its expiry date, which the picker
	// shows apart from the live ones.
	Expired bool `json:"expired"`
	// OwnerID and OwnerName say whose wishlist it is: a wish can be on a
	// shared wishlist its owner collaborates on.
	OwnerID   uuid.UUID `json:"owner_id"`
	OwnerName string    `json:"owner_name"`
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

// The states of a WishClaim. Only an active claim counts toward the wish's
// quantity or shows on its lists; the others are kept as history. A released
// claim was taken back by its people; an archived one ended when someone who
// manages the wish said they got it, or still want it.
const (
	WishClaimActive   = "active"
	WishClaimReleased = "released"
	WishClaimArchived = "archived"
)

// Why a WishClaim was archived. A wish received early was marked as received
// when the occasion its people were buying it for hadn't been, or nothing says
// it had, so theirs may not be the one that was received. One received in part
// is still wanted, and nobody knows whose were received. A removed one was
// deleted, or left the sight of everyone on the claim.
const (
	WishClaimWishReceived       = "received"
	WishClaimWishReceivedEarly  = "received_early"
	WishClaimWishReceivedInPart = "received_in_part"
	WishClaimWishWantedAgain    = "wanted_again"
	WishClaimWishRemoved        = "removed"
)

// The progress of a WishClaim, which the people on it track for themselves:
// planned, then bought, then given. It is only a label for them and changes
// nothing about the claim; an active claim holds its units whatever its
// progress.
const (
	WishClaimPlanned = "planned"
	WishClaimBought  = "bought"
	WishClaimGiven   = "given"
)

// ValidWishClaimProgress reports whether progress is one of the progress
// values a claim can have.
func ValidWishClaimProgress(progress string) bool {
	return progress == WishClaimPlanned || progress == WishClaimBought || progress == WishClaimGiven
}

// WishClaim is one purchase of a wish: Quantity units of it, bought by the
// people in its WishClaimParticipant rows. UserID is the organizer, the
// participant who has been on it longest. Enabled mirrors State ==
// WishClaimActive, so an older version reading the table sees the same live
// claims. OpenToJoin lets others who could claim the wish join the claim
// themselves and chip in on its units (#182); only the organizer sets it.
type WishClaim struct {
	GormModel
	WishID   uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Wish     Wish      `json:"wish" gorm:"not null;"`
	UserID   uuid.UUID `json:"" gorm:"type:varchar(100);"`
	User     User      `json:"user" gorm:"not null;"`
	Enabled  bool      `json:"enabled" gorm:"not null;default: true"`
	Quantity int       `json:"quantity" gorm:"not null;default:1"`
	State    string    `json:"state" gorm:"type:varchar(20);not null;default:active;index"`
	// OpenToJoin defaults to false, so claims from before it existed stay
	// closed.
	OpenToJoin bool `json:"open_to_join" gorm:"not null;default:false"`
	// Progress and Note are the plan the people on the claim share; see
	// WishClaimPlan. Claims from before them start as planned, with no note.
	Progress string `json:"progress" gorm:"type:varchar(20);not null;default:planned"`
	Note     string `json:"note"`
	// WishlistID is the wishlist the claim was made through, which the "My
	// claims" page lists it under while its people can see it. Claims from
	// before it was kept have none.
	WishlistID *uuid.UUID `json:"wishlist_id" gorm:"type:varchar(100);default:null"`
	// Price is what the gift costs the people on the claim in all, for all
	// the units it covers together, when they've said: the wish's own price
	// may be wrong, out of date or missing (#254). It is part of the plan, so the wish's
	// owner never sees it.
	Price *float64 `json:"price" gorm:"default:null"`
	// ArchivedAt and ArchiveReason say when and why an archived claim ended.
	// WishName and WishPrice are the wish's then: its people may since have
	// lost sight of the wish, and mustn't follow what becomes of it.
	ArchivedAt    *time.Time `json:"-" gorm:"default:null"`
	ArchiveReason string     `json:"-" gorm:"type:varchar(20)"`
	WishName      string     `json:"-"`
	WishPrice     *float64   `json:"-" gorm:"default:null"`
	// ResumedAt is when one of its people last said they were still giving
	// the gift, which made the claim live again, or nil; see Since.
	ResumedAt *time.Time `json:"-" gorm:"default:null"`
	// ProgressBefore is what Progress was before one of its people answered
	// that they gave the gift, so they can take it back, or empty.
	ProgressBefore string `json:"-" gorm:"type:varchar(20)"`
}

// Since is when its people last took on giving the gift.
func (claim WishClaim) Since() time.Time {
	if claim.ResumedAt != nil {
		return *claim.ResumedAt
	}
	return claim.CreatedAt
}

// CanResume reports whether an archived claim can be live again when one of
// its people is still giving the gift: its wish may still be wanted, and they
// haven't given it.
func (claim WishClaim) CanResume() bool {
	switch claim.ArchiveReason {
	case WishClaimWishWantedAgain, WishClaimWishReceivedInPart, WishClaimWishRemoved:
		return claim.State == WishClaimArchived && !claim.CountsAsGiven()
	}
	return false
}

// EndsWithNewClaim reports whether an archived claim is a question that its
// people settle by claiming the wish again. One about a wish received in part
// isn't: they may have given one, and be claiming another.
func (claim WishClaim) EndsWithNewClaim() bool {
	return claim.State == WishClaimArchived && claim.ArchiveReason != WishClaimWishReceivedInPart && !claim.CountsAsGiven()
}

// CountsAsGiven reports whether a claim is a gift its people have given: they
// said so, or they had bought it and the wish was received on its occasion.
// Everything else is for them to say (see WishClaimWishReceivedEarly). Archiving a
// claim leaves its progress alone, so putting the wish back restores it as it
// was; what to make of it is worked out here instead.
func (claim WishClaim) CountsAsGiven() bool {
	return claim.Progress == WishClaimGiven ||
		claim.Progress == WishClaimBought && claim.State == WishClaimArchived && claim.ArchiveReason == WishClaimWishReceived
}

// WishClaimParticipant puts a user on a claim. Participants are removed with
// a hard delete, so the unique index lets someone who left join again.
// Someone who takes an archived claim off their page is only dismissed from
// it, as the claim comes back if the wish was marked as received by mistake.
type WishClaimParticipant struct {
	GormModel
	ClaimID uuid.UUID `json:"claim_id" gorm:"type:varchar(100);not null;uniqueIndex:idx_wish_claim_participant"`
	UserID  uuid.UUID `json:"user_id" gorm:"type:varchar(100);not null;uniqueIndex:idx_wish_claim_participant;index"`
	// Contribution is how much this person pays toward the claim, as they
	// set it themselves, or nil when they haven't said.
	Contribution *float64   `json:"contribution" gorm:"default:null"`
	DismissedAt  *time.Time `json:"-" gorm:"default:null"`
}

// WishClaimObject is a live claim as the API shows it. User is the organizer
// and Participants everyone on the claim, the organizer included; either may
// be masked as "Hidden User".
type WishClaimObject struct {
	GormModel
	Wish         uuid.UUID     `json:"wish_id"`
	User         UserMinimal   `json:"user"`
	Participants []UserMinimal `json:"participants"`
	Quantity     int           `json:"quantity"`
	Enabled      bool          `json:"enabled"`
	OpenToJoin   bool          `json:"open_to_join"`
	// Plan is only filled in on the viewer's own claim, in the answers that
	// list the viewer's claims (GET /claims) or change a plan; everywhere
	// else it is left out.
	Plan *WishClaimPlan `json:"plan,omitempty"`
	// Since is WishClaim.Since, for working out which occasion it was for.
	Since time.Time `json:"-"`
}

// WishClaimPlan is how the people on a claim plan the gift: how far they've
// got, a note they all see and change, what it costs them in all (nil when
// they go by the wish's price), and how much each of them pays.
type WishClaimPlan struct {
	Progress      string                        `json:"progress"`
	Note          string                        `json:"note"`
	Price         *float64                      `json:"price"`
	Contributions []WishClaimContributionObject `json:"contributions"`
}

// WishClaimContributionObject is what one person on a claim pays toward it.
// User is masked the same way as on the claim's participants, so a co-buyer
// shown as "Hidden User" keeps their amount but not their ID.
type WishClaimContributionObject struct {
	User   UserMinimal `json:"user"`
	Amount *float64    `json:"amount"`
}

// WishClaimPlanRequest changes the plan of the caller's claim of a wish
// (PATCH /wishes/:id/claim/plan). Each field is changed only when given, and
// at least one must be. Contribution is the caller's own amount;
// ClearContribution removes it instead. Price is what the gift costs the
// people on the claim; ClearPrice goes back to the wish's price.
type WishClaimPlanRequest struct {
	Progress          *string  `json:"progress" sanitize:"trim"`
	Note              *string  `json:"note" sanitize:"trim,text"`
	Contribution      *float64 `json:"contribution"`
	ClearContribution bool     `json:"clear_contribution"`
	Price             *float64 `json:"price"`
	ClearPrice        bool     `json:"clear_price"`
	// Contributions sets what each person listed pays, a nil amount
	// clearing it. Anyone may list themselves; only the organizer may list
	// others.
	Contributions []WishClaimContributionChange `json:"contributions"`
	// Quantity, OpenToJoin, AddParticipants and RemoveParticipants change
	// the claim itself, as only its organizer may. Someone added can be
	// given an amount in Contributions in the same request.
	Quantity           *int        `json:"quantity"`
	OpenToJoin         *bool       `json:"open_to_join"`
	AddParticipants    []uuid.UUID `json:"add_participants"`
	RemoveParticipants []uuid.UUID `json:"remove_participants"`
}

// WishClaimContributionChange sets what one person on a claim pays: Amount,
// or nothing when it is nil.
type WishClaimContributionChange struct {
	UserID uuid.UUID `json:"user_id"`
	Amount *float64  `json:"amount"`
}

// ClaimOverviewObject is one of the caller's claims as the "My claims" page
// lists it: the wish as the caller sees it through Wishlist, one of its
// lists they can see, with the plan on the caller's claim filled in.
type ClaimOverviewObject struct {
	Wish     WishObject          `json:"wish"`
	Wishlist ClaimWishlistObject `json:"wishlist"`
}

// ArchivedClaimObject is one of the caller's archived claims, as the "Given
// gifts" and "Need an answer" sections of the "My claims" page list it. Wish
// only holds what the claim kept of the wish, who it was for and the claim
// itself, with its plan. Wishlist is a list the caller can claim the wish on
// again, or nil. CanRestore is set when their old claim can be live again.
type ArchivedClaimObject struct {
	Wish       WishObject           `json:"wish"`
	Wishlist   *ClaimWishlistObject `json:"wishlist"`
	CanRestore bool                 `json:"can_restore"`
	ArchivedAt time.Time            `json:"archived_at"`
	Reason     string               `json:"reason"`
}

// ReceivedWishObject is a wish on the "Received gifts" page. It says nothing
// about claims. CanChange is set for someone who may put it back or delete
// it, and NeedsWishlist when every list it was on is gone, so putting it back
// takes picking one. AddsToWish is set when the rest of the wish is still on
// its lists, which putting this back adds to, and RestReceived when the rest was
// received too, and stays so when this is put back.
type ReceivedWishObject struct {
	ID              uuid.UUID         `json:"id"`
	Name            string            `json:"name"`
	Note            string            `json:"note"`
	Price           *float64          `json:"price"`
	URL             string            `json:"url"`
	Image           bool              `json:"image"`
	Quantity        int               `json:"quantity"`
	Owner           UserMinimal       `json:"owner"`
	ReceivedAt      time.Time         `json:"received_at"`
	Wishlists       []WishlistMinimal `json:"wishlists"`
	CanChange       bool              `json:"can_change"`
	NeedsWishlist   bool              `json:"needs_wishlist"`
	AddsToWish      bool              `json:"adds_to_wish"`
	RestReceived    bool              `json:"rest_received"`
	Currency        string            `json:"currency"`
	CurrencyPadding bool              `json:"currency_padding"`
	CurrencyLeft    bool              `json:"currency_left"`
}

// AfterOccasionRequest says what became of the wishes on a wishlist once its
// occasion is over: those received, and those still wanted, which can be
// claimed again. Wishes in neither stay as they are. GotQuantities says how
// many were received of a wish in Got, all of them when it is left out.
type AfterOccasionRequest struct {
	Got           []uuid.UUID       `json:"got"`
	GotQuantities map[uuid.UUID]int `json:"got_quantities"`
	StillWant     []uuid.UUID       `json:"still_want"`
}

// GotWishRequest marks a wish as received: Quantity of it, or all of it when
// that is left out.
type GotWishRequest struct {
	Quantity *int `json:"quantity"`
}

// PutBackWishRequest puts a received wish back on its wishlists. Undo says it
// was marked as received by mistake, which restores its claims; otherwise it
// can be claimed anew. WishlistID is the list to put it on when all of its
// own are gone.
type PutBackWishRequest struct {
	Undo       bool       `json:"undo"`
	WishlistID *uuid.UUID `json:"wishlist_id"`
}

// ClaimWishlistObject is the occasion a claim is listed under: the wishlist
// the caller sees the wish through.
type ClaimWishlistObject struct {
	ID      uuid.UUID  `json:"id"`
	Name    string     `json:"name"`
	Date    *time.Time `json:"date"`
	Expires bool       `json:"expires"`
}

// WishClaimCreationRequest claims a wish, changes a claim, joins one or
// leaves one, through the wishlist in WishlistID.
//   - Claiming (POST /wishes/:id/claim): Quantity is the units claimed; left
//     out, a claim takes one.
//   - Changing (PATCH /wishes/:id/claim): Quantity and OpenToJoin are each
//     changed only when given, and at least one must be.
//   - Joining (POST /wishes/:id/claim/join): ClaimID is required and names the
//     claim to join. A wish that wants several units can have several claims,
//     more than one of them open, so the server never picks one; the IDs are
//     the "id" of each entry in a wish's "wishclaim" list.
//   - Leaving (POST /wishes/:id/claim/leave, or /unclaim): takes the caller off
//     the claim they're on; WishlistID is optional, and no other field is read.
type WishClaimCreationRequest struct {
	WishlistID *uuid.UUID `json:"wishlist_id"`
	Quantity   int        `json:"quantity"`
	ClaimID    *uuid.UUID `json:"claim_id"`
	OpenToJoin *bool      `json:"open_to_join"`
	// Note and Contribution start the plan of a new claim, and Contribution
	// sets what the caller pays when joining one; the claim's note is its
	// own.
	Note         *string  `json:"note" sanitize:"trim,text"`
	Contribution *float64 `json:"contribution"`
}
