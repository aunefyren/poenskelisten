package database

import (
	"aunefyren/poenskelisten/models"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	moderncsqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrWishNotOnWishlist means an enabled wish isn't placed on that wishlist, or
// the wishlist is deleted.
var ErrWishNotOnWishlist = errors.New("wish is not on that wishlist")

// ErrWishAlreadyOnWishlist means the wish is already placed on that wishlist.
var ErrWishAlreadyOnWishlist = errors.New("wish is already on that wishlist")

// GetWishlistsByWishID returns the live wishlists an enabled wish is on, in
// the order it was placed on them. A deleted wishlist is left out: nobody can
// see or change a wish through it, so it mustn't count when deciding who may
// change the wish.
func GetWishlistsByWishID(wishID uuid.UUID) ([]models.Wishlist, error) {
	var wishlists []models.Wishlist

	err := Instance.
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wishlist_id = wishlists.id").
		Joins("JOIN wishes ON wishes.id = wishlist_wishes.wish_id AND wishes.deleted_at IS NULL").
		Where("wishlists.enabled = ? AND wishes.enabled = ? AND wishes.id = ?", true, true, wishID).
		Order("wishlist_wishes.created_at ASC").
		Find(&wishlists).Error
	if err != nil {
		return []models.Wishlist{}, err
	}

	return wishlists, nil
}

// GetWishPlacements returns every placement of a wish, on live and deleted
// wishlists alike, so a deleted wish's categories can all be tidied up.
func GetWishPlacements(wishID uuid.UUID) ([]models.WishlistWish, error) {
	var placements []models.WishlistWish

	err := Instance.
		Where("wishlist_wishes.wish_id = ?", wishID).
		Order("wishlist_wishes.created_at ASC").
		Find(&placements).Error
	if err != nil {
		return []models.WishlistWish{}, err
	}

	return placements, nil
}

// GetWishOnWishlist returns an enabled wish as it is placed on a live
// wishlist: its WishlistID and CategoryID are that placement's, not the
// first placement's that the wishes table mirrors. It returns nil when the
// wish isn't on that wishlist.
func GetWishOnWishlist(wishID uuid.UUID, wishlistID uuid.UUID) (*models.Wish, error) {
	var placement models.WishlistWish

	record := Instance.
		Joins("JOIN wishlists ON wishlists.id = wishlist_wishes.wishlist_id AND wishlists.deleted_at IS NULL").
		Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ? AND wishlists.enabled = ?", wishID, wishlistID, true).
		Find(&placement)
	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, nil
	}

	wish, err := GetWishByWishID(wishID)
	if err != nil || wish == nil {
		return nil, err
	}

	wish.WishlistID = placement.WishlistID
	wish.CategoryID = placement.CategoryID
	return wish, nil
}

// AddWishToWishlist places a wish on another wishlist with the given
// category there. Placing it twice returns ErrWishAlreadyOnWishlist.
func AddWishToWishlist(wishID uuid.UUID, wishlistID uuid.UUID, categoryID *uuid.UUID) error {
	placement := models.WishlistWish{WishlistID: wishlistID, WishID: wishID, CategoryID: categoryID}
	placement.ID = uuid.New()

	record := Instance.Create(&placement)
	if isUniqueViolation(record.Error) {
		return ErrWishAlreadyOnWishlist
	} else if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return errors.New("placement not added to database")
	}
	return nil
}

// RemoveWishFromWishlist takes a wish off one wishlist, and points the
// columns the wishes table mirrors at its next placement, if it has one.
func RemoveWishFromWishlist(wishID uuid.UUID, wishlistID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		record := tx.Unscoped().
			Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", wishID, wishlistID).
			Delete(&models.WishlistWish{})
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return ErrWishNotOnWishlist
		}
		return syncWishMirror(tx, wishID)
	})
}

// syncWishMirror copies a wish's first placement into wishes.wishlist_id and
// wishes.category_id, which an older version reads. A wish with no
// placement left keeps its last values.
func syncWishMirror(tx *gorm.DB, wishID uuid.UUID) error {
	var first models.WishlistWish
	record := tx.
		Where("wishlist_wishes.wish_id = ?", wishID).
		Order("wishlist_wishes.created_at ASC").
		Limit(1).
		Find(&first)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return nil
	}

	return tx.Model(&models.Wish{}).
		Where("wishes.id = ?", wishID).
		UpdateColumns(map[string]interface{}{"wishlist_id": first.WishlistID, "category_id": first.CategoryID}).Error
}

// Get wish by wish ID
func GetWishByWishID(wishID uuid.UUID) (*models.Wish, error) {
	var wish models.Wish

	wishRecord := Instance.
		Where("id = ? AND enabled = ?", wishID, true).
		Find(&wish)

	if wishRecord.Error != nil {
		return nil, wishRecord.Error
	} else if wishRecord.RowsAffected != 1 {
		return nil, nil
	}

	return &wish, nil
}

// UpdateWishInDB saves the wish's own fields and its category on the
// wishlist in Wish.WishlistID (see GetWishOnWishlist). The mirrored
// wishes.wishlist_id and wishes.category_id are left to syncWishMirror, so
// saving a wish read through its second wishlist doesn't point them there.
func UpdateWishInDB(wishOriginal models.Wish) (wish models.Wish, err error) {
	wish = wishOriginal

	err = Instance.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("wishlist_id", "category_id").Save(&wish).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.WishlistWish{}).
			Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", wish.ID, wish.WishlistID).
			Update("category_id", wish.CategoryID).Error; err != nil {
			return err
		}
		return syncWishMirror(tx, wish.ID)
	})

	return wish, err
}

// GetWishIDsOnlyOnWishlist returns the IDs of the wishes on a wishlist,
// enabled or not, that no other live wishlist shows, so cleanup of per-wish
// files can't miss any and leaves those of shared wishes alone.
func GetWishIDsOnlyOnWishlist(wishlistID uuid.UUID) ([]uuid.UUID, error) {
	var wishIDs []uuid.UUID
	err := Instance.
		Model(&models.WishlistWish{}).
		Where("wishlist_wishes.wishlist_id = ?", wishlistID).
		Where(`NOT EXISTS (SELECT 1 FROM wishlist_wishes others
			JOIN wishlists ON wishlists.id = others.wishlist_id AND wishlists.enabled = ? AND wishlists.deleted_at IS NULL
			WHERE others.wish_id = wishlist_wishes.wish_id AND others.wishlist_id <> ?)`, true, wishlistID).
		Pluck("wishlist_wishes.wish_id", &wishIDs).Error
	return wishIDs, err
}

// GetWishesFromWishlist returns the enabled wishes on a wishlist as placed on
// it: each one's WishlistID and CategoryID are this wishlist's placement.
func GetWishesFromWishlist(WishlistID uuid.UUID) (bool, []models.Wish, error) {
	var wishes []models.Wish
	wishRecords := Instance.
		Order("wishes.created_at ASC").
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wish_id = wishes.id").
		Where("wishes.enabled = ? AND wishlist_wishes.wishlist_id = ?", true, WishlistID).
		Joins("JOIN users ON users.id = wishes.owner_id").
		Where("users.enabled = ?", true).
		Find(&wishes)

	if wishRecords.Error != nil {
		return false, []models.Wish{}, wishRecords.Error
	} else if wishRecords.RowsAffected < 1 {
		return false, []models.Wish{}, nil
	}

	var placements []models.WishlistWish
	if err := Instance.
		Where("wishlist_wishes.wishlist_id = ?", WishlistID).
		Find(&placements).Error; err != nil {
		return false, []models.Wish{}, err
	}
	categories := make(map[uuid.UUID]*uuid.UUID, len(placements))
	for _, placement := range placements {
		categories[placement.WishID] = placement.CategoryID
	}
	for i := range wishes {
		wishes[i].WishlistID = WishlistID
		wishes[i].CategoryID = categories[wishes[i].ID]
	}

	return true, wishes, nil
}

// get wish claims from wish, returns empty array without error if none are found.
func GetWishClaimFromWish(WishID uuid.UUID) ([]models.WishClaimObject, error) {
	var wishClaim models.WishClaim
	var wishWithUser models.WishClaimObject
	var wishArrayWithUser []models.WishClaimObject

	wishClaimRecords := Instance.
		Where("wish_claims.enabled = ? AND wish_claims.wish_id = ?", true, WishID).
		Joins("JOIN users ON users.id = wish_claims.user_id").
		Where("users.enabled = ?", true).
		Find(&wishClaim)

	if wishClaimRecords.Error != nil {
		return []models.WishClaimObject{}, wishClaimRecords.Error
	} else if wishClaimRecords.RowsAffected < 1 {
		return []models.WishClaimObject{}, nil
	}

	userObject, err := GetUserInformation(wishClaim.UserID)
	if err != nil {
		return []models.WishClaimObject{}, err
	}

	profile := UserProfile(userObject)
	userObjectMinimal := models.UserMinimal{
		GormModel: profile.GormModel,
		FirstName: profile.FirstName,
		LastName:  profile.LastName,
	}

	wishWithUser.User = userObjectMinimal
	wishWithUser.CreatedAt = wishClaim.CreatedAt
	wishWithUser.DeletedAt = wishClaim.DeletedAt
	wishWithUser.Enabled = wishClaim.Enabled
	wishWithUser.ID = wishClaim.ID
	wishWithUser.UpdatedAt = wishClaim.UpdatedAt
	wishWithUser.Wish = wishClaim.WishID

	wishArrayWithUser = append(wishArrayWithUser, wishWithUser)

	return wishArrayWithUser, err
}

// Verify if a user ID is an owner of a wish
func VerifyUserOwnershipToWish(UserID uuid.UUID, WishID uuid.UUID) (bool, error) {
	var wish models.Wish

	wishRecord := Instance.
		Where("id = ? AND enabled = ? AND owner_id = ?", WishID, true, UserID).
		Find(&wish)

	if wishRecord.Error != nil {
		return false, wishRecord.Error
	} else if wishRecord.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Verify if a user ID is an owner of a wish
func VerifyUserOwnershipToWishClaimByWish(UserID uuid.UUID, WishID uuid.UUID) (bool, error) {
	var wishClaim models.WishClaim

	wishClaimRecord := Instance.
		Where("enabled = ? AND wish_id = ? AND user_id = ?", true, WishID, UserID).
		Find(&wishClaim)

	if wishClaimRecord.Error != nil {
		return false, wishClaimRecord.Error
	} else if wishClaimRecord.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Verify if a user ID is an owner of a wish
func VerifyWishIsClaimed(WishID uuid.UUID) (bool, error) {
	var wishClaim models.WishClaim

	wishClaimRecord := Instance.
		Where("wish_claims.enabled = ? AND wish_claims.wish_id = ?", true, WishID).
		Joins("JOIN users ON users.id = wish_claims.user_id").
		Where("users.enabled = ?", true).
		Find(&wishClaim)

	if wishClaimRecord.Error != nil {
		return false, wishClaimRecord.Error
	} else if wishClaimRecord.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Set wish claim to disabled
func DeleteWishClaimByUserAndWish(WishID uuid.UUID, UserID uuid.UUID) error {
	var wishClaim models.WishClaim

	wishClaimRecords := Instance.
		Model(wishClaim).
		Where("wish_id = ? AND user_id = ? AND enabled = ?", WishID, UserID, true).
		Update("enabled", false)

	if wishClaimRecords.Error != nil {
		return wishClaimRecords.Error
	}
	if wishClaimRecords.RowsAffected != 1 {
		return errors.New("Failed to delete wish claim membership in database.")
	}
	return nil
}

// CreateWishInDB stores the wish and places it on Wish.WishlistID, with
// Wish.CategoryID as its category there.
func CreateWishInDB(wishDB models.Wish) (wish models.Wish, err error) {
	return CreateWishOnWishlists(wishDB, nil)
}

// CreateWishOnWishlists stores the wish, places it on Wish.WishlistID with
// Wish.CategoryID as its category there, and on each of otherWishlistIDs
// with no category. It all happens at once, so a wish is never left on only
// some of the lists it was created for.
func CreateWishOnWishlists(wishDB models.Wish, otherWishlistIDs []uuid.UUID) (wish models.Wish, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
		record := tx.Create(&wishDB)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return errors.New("Wish not added to database.")
		}

		placements := []models.WishlistWish{{WishlistID: wishDB.WishlistID, WishID: wishDB.ID, CategoryID: wishDB.CategoryID}}
		for _, wishlistID := range otherWishlistIDs {
			placements = append(placements, models.WishlistWish{WishlistID: wishlistID, WishID: wishDB.ID})
		}
		for i := range placements {
			placements[i].ID = uuid.New()
			if err := tx.Create(&placements[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.Wish{}, err
	}

	return wishDB, nil
}

// EnsureWishPlacements places every wish on the list in wishes.wishlist_id
// that isn't on it yet: wishes from before a wish could be on several lists,
// and wishes an older version created after a downgrade. It also copies
// wishes.category_id onto that placement, which an older version may have
// changed. ON CONFLICT DO NOTHING lets two instances start at once.
func EnsureWishPlacements() error {
	var wishes []models.Wish
	err := Instance.
		Select("wishes.id", "wishes.wishlist_id", "wishes.category_id").
		Where("wishes.wishlist_id IS NOT NULL AND wishes.wishlist_id NOT IN (?, ?)", "", uuid.Nil.String()).
		Where("NOT EXISTS (SELECT 1 FROM wishlist_wishes WHERE wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.wishlist_id = wishes.wishlist_id)").
		Find(&wishes).Error
	if err != nil {
		return err
	}

	placements := make([]models.WishlistWish, 0, len(wishes))
	for _, wish := range wishes {
		placement := models.WishlistWish{WishlistID: wish.WishlistID, WishID: wish.ID, CategoryID: wish.CategoryID}
		placement.ID = uuid.New()
		placements = append(placements, placement)
	}
	if len(placements) > 0 {
		if err := Instance.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&placements, 500).Error; err != nil {
			return err
		}
	}

	return Instance.Exec(`UPDATE wishlist_wishes SET category_id = (
		SELECT wishes.category_id FROM wishes WHERE wishes.id = wishlist_wishes.wish_id
	) WHERE EXISTS (
		SELECT 1 FROM wishes WHERE wishes.id = wishlist_wishes.wish_id AND wishes.wishlist_id = wishlist_wishes.wishlist_id
	)`).Error
}

// ErrWishAlreadyClaimed means the wish got a live claim before this one was
// stored.
var ErrWishAlreadyClaimed = errors.New("Wish is already claimed.")

// CreateWishClaimInDB stores a claim unless the wish already has a live one.
// Callers check first for a friendly answer, but two claims checked at once
// both find the wish free; the unique index from EnsureOneClaimPerWish turns
// the second insert away, and on MySQL, which has no partial index, the wish
// is locked while its claims are counted.
func CreateWishClaimInDB(wishClaimDB models.WishClaim) (wishClaim models.WishClaim, err error) {
	if Instance.Dialector.Name() == "mysql" {
		err = Instance.Transaction(func(tx *gorm.DB) error {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", wishClaimDB.WishID).Find(&models.Wish{}).Error; err != nil {
				return err
			}
			var live int64
			if err := tx.Model(&models.WishClaim{}).
				Joins("JOIN users ON users.id = wish_claims.user_id").
				Where("wish_claims.wish_id = ? AND wish_claims.enabled = ? AND users.enabled = ?", wishClaimDB.WishID, true, true).
				Count(&live).Error; err != nil {
				return err
			} else if live > 0 {
				return ErrWishAlreadyClaimed
			}
			return insertWishClaim(tx, &wishClaimDB)
		})
	} else {
		err = insertWishClaim(Instance, &wishClaimDB)
	}
	if err != nil {
		return models.WishClaim{}, err
	}
	return wishClaimDB, nil
}

func insertWishClaim(db *gorm.DB, wishClaim *models.WishClaim) error {
	record := db.Create(wishClaim)
	if isUniqueViolation(record.Error) {
		return ErrWishAlreadyClaimed
	} else if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return errors.New("WishClaim not added to database.")
	}
	return nil
}

// EnsureOneClaimPerWish adds the unique index that refuses a second live
// claim on a wish. Claims that would break it are released first: those of
// disabled accounts, which already count as free, and all but the oldest
// live claim of a wish claimed twice by an earlier race.
func EnsureOneClaimPerWish() error {
	if Instance.Dialector.Name() == "mysql" {
		return nil
	}
	if err := Instance.Exec("UPDATE wish_claims SET enabled = ? WHERE enabled = ? AND user_id IN (SELECT id FROM users WHERE enabled = ?)", false, true, false).Error; err != nil {
		return err
	}
	if err := Instance.Exec(`UPDATE wish_claims SET enabled = ? WHERE id IN (
		SELECT id FROM (
			SELECT id, ROW_NUMBER() OVER (PARTITION BY wish_id ORDER BY created_at, id) AS position
			FROM wish_claims WHERE enabled = ? AND deleted_at IS NULL
		) ranked WHERE position > 1)`, false, true).Error; err != nil {
		return err
	}
	return Instance.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_wish_claims_one_live ON wish_claims (wish_id) WHERE enabled AND deleted_at IS NULL").Error
}

// DisableWishClaimsOfUser releases every claim of a user whose account is
// deleted, so their wishes can be claimed again.
func DisableWishClaimsOfUser(userID uuid.UUID) error {
	return Instance.Model(&models.WishClaim{}).
		Where("user_id = ? AND enabled = ?", userID, true).
		Update("enabled", false).Error
}

// isUniqueViolation recognises a broken unique index. GORM translates
// PostgreSQL's error, but not the modernc SQLite driver's.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if translator, ok := Instance.Dialector.(gorm.ErrorTranslator); ok && errors.Is(translator.Translate(err), gorm.ErrDuplicatedKey) {
		return true
	}
	var sqliteErr *moderncsqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
