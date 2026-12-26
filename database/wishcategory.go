package database

import (
	"aunefyren/poenskelisten/models"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Create a wish category
func CreateWishCategoryInDB(category models.WishCategory) error {
	record := Instance.Create(&category)

	if record.Error != nil {
		return record.Error
	}
	if record.RowsAffected != 1 {
		return errors.New("wish category not added to database")
	}

	return nil
}

// Get all enabled categories for a wishlist, ordered for stable display
func GetWishCategoriesFromWishlist(wishlistID uuid.UUID) ([]models.WishCategory, error) {
	var categories []models.WishCategory

	record := Instance.
		Order("wish_categories.sort_order ASC").
		Order("wish_categories.created_at ASC").
		Where("enabled = ? AND wishlist_id = ?", true, wishlistID).
		Find(&categories)

	if record.Error != nil {
		return []models.WishCategory{}, record.Error
	}

	return categories, nil
}

// Get a single enabled category by ID. Returns nil without error when not found.
func GetWishCategoryByID(categoryID uuid.UUID) (*models.WishCategory, error) {
	var category models.WishCategory

	record := Instance.
		Where("id = ? AND enabled = ?", categoryID, true).
		Find(&category)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, nil
	}

	return &category, nil
}

// Get an enabled category by name within a wishlist. Returns nil without error
// when no match exists. Used to re-use a category when a wish is created with a
// category name that already exists, rather than duplicating it.
func GetWishCategoryByNameInWishlist(name string, wishlistID uuid.UUID) (*models.WishCategory, error) {
	var category models.WishCategory

	record := Instance.
		Where("enabled = ? AND wishlist_id = ? AND name = ?", true, wishlistID, name).
		Limit(1).
		Find(&category)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, nil
	}

	return &category, nil
}

// Get the sort order to assign to the next category added to a wishlist, so new
// categories sort after existing ones.
func GetNextWishCategorySortOrder(wishlistID uuid.UUID) (int, error) {
	var maxOrder *int

	record := Instance.
		Model(&models.WishCategory{}).
		Where("enabled = ? AND wishlist_id = ?", true, wishlistID).
		Select("MAX(sort_order)").
		Scan(&maxOrder)

	if record.Error != nil {
		return 0, record.Error
	}
	if maxOrder == nil {
		return 0, nil
	}

	return *maxOrder + 1, nil
}

// Count the wishes currently assigned to a category, received ones too, as
// they return to it when they are put back. Used to auto-clean up categories
// that have become empty.
func CountEnabledWishesInCategory(categoryID uuid.UUID) (int64, error) {
	var count int64

	record := Instance.
		Model(&models.WishlistWish{}).
		Joins("JOIN wishes ON wishes.id = wishlist_wishes.wish_id AND wishes.deleted_at IS NULL").
		Where("(wishes.enabled = ? OR wishes.received_at IS NOT NULL) AND wishlist_wishes.category_id = ?", true, categoryID).
		Count(&count)

	if record.Error != nil {
		return 0, record.Error
	}

	return count, nil
}

// Detach every wish from a category, on its placements and on the
// wishes.category_id column they mirror.
func ClearWishCategoryFromWishes(categoryID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.WishlistWish{}).
			Where("wishlist_wishes.category_id = ?", categoryID).
			Update("category_id", nil).Error; err != nil {
			return err
		}
		return tx.Model(&models.Wish{}).
			Where("wishes.category_id = ?", categoryID).
			Update("category_id", nil).Error
	})
}

// Soft-delete a category and detach any wishes still pointing at it.
func DeleteWishCategory(categoryID uuid.UUID) error {
	// Detach wishes first so no wish is left referencing a disabled category.
	err := ClearWishCategoryFromWishes(categoryID)
	if err != nil {
		return err
	}

	var category models.WishCategory

	record := Instance.
		Model(category).
		Where("id = ?", categoryID).
		Update("enabled", false)

	if record.Error != nil {
		return record.Error
	}
	if record.RowsAffected != 1 {
		return errors.New("failed to delete wish category in database")
	}

	return nil
}
