package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"image"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func GetWishesFromWishlist(context *gin.Context) {

	// Create wish request
	var wishlist_id string

	wishlist_id, okay := context.GetQuery("wishlist")
	if !okay {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get wishlist from request."})
		context.Abort()
		return
	}

	// Get user ID
	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to parse request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	// Parse wishlist id
	wishlist_id_int, err := utilities.ParseID(wishlist_id)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	canView, err := userCanViewWishlist(UserID, wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to verify access to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access to wishlist."})
		context.Abort()
		return
	} else if !canView {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of, or an owner of this group."})
		context.Abort()
		return
	}

	_, wishes, err := database.GetWishesFromWishlist(wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to get wishes from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishes from database."})
		context.Abort()
		return
	}

	wishObjects, err := ConvertWishesToWishObjects(wishes, &UserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishes to wish objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wishes to wish objects."})
		context.Abort()
		return
	}

	owner_id, err := database.GetWishlistOwner(wishlist_id_int)
	if errors.Is(err, database.ErrWishlistNotFound) {
		// The wishlist was deleted after the access check.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to get wishlist owner. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist owner."})
		context.Abort()
		return
	}

	wishlistCollabs, err := database.GetWishlistCollaboratorsFromWishlist(wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to get wishlist collaborators. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist collaborators."})
		context.Abort()
		return
	}

	wishlistCollabsIntArray := []uuid.UUID{}
	for _, wishlistCollab := range wishlistCollabs {
		wishlistCollabsIntArray = append(wishlistCollabsIntArray, wishlistCollab.UserID)
	}

	// Sort wishes by creation date
	sort.Slice(wishObjects, func(i, j int) bool {
		return wishObjects[j].UpdatedAt.Before(wishObjects[i].UpdatedAt)
	})

	context.JSON(http.StatusOK, gin.H{
		"owner_id":      owner_id,
		"collaborators": wishlistCollabsIntArray,
		"wishes":        wishObjects, "message": "Wishes retrieved.",
		"currency":         config.ConfigFile.PoenskelistenCurrency,
		"currency_padding": config.ConfigFile.PoenskelistenCurrencyPad,
		"currency_left":    config.ConfigFile.PoenskelistenCurrencyLeft,
	})
}

func ConvertWishToWishObject(wish models.Wish, requestUserID *uuid.UUID) (models.WishObject, error) {

	wishObject := models.WishObject{}

	ownerProfile, err := database.GetUserProfile(wish.OwnerID)
	if err != nil {
		logger.Log.Error("Failed to get information about wish owner for wish'" + wish.ID.String() + "' and user '" + wish.OwnerID.String() + "'. Returning. Error: " + err.Error())
		return models.WishObject{}, err
	}

	wishClaimObject, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to get wish claims wish'" + wish.ID.String() + "'. Returning. Error: " + err.Error())
		return models.WishObject{}, err
	}

	wishlistFound, wishlist, err := database.GetWishlistByWishlistID(wish.WishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist for wish'" + wish.ID.String() + "'. Returning. Error: " + err.Error())
		return models.WishObject{}, err
	} else if !wishlistFound {
		logger.Log.Error("Failed to find wishlist '" + wish.WishlistID.String() + "' for wish '" + wish.ID.String() + "'. Returning.")
		return models.WishObject{}, errors.New("wishlist not found for wish")
	}

	wishlistOwnerUser, err := database.GetUserProfile(wishlist.OwnerID)
	if err != nil {
		logger.Log.Error("Failed to get information about wishlist owner for wish'" + wish.ID.String() + "' and user '" + wishlist.OwnerID.String() + "'. Returning. Error: " + err.Error())
		return models.WishObject{}, err
	}

	imageExists, err := CheckIfWishImageExists(wish.ID)
	if err != nil {
		logger.Log.Warn("Failed to check if wish'" + wish.ID.String() + "' had image. Setting to false. Error: " + err.Error())
		wishObject.Image = false
	} else if imageExists {
		wishObject.Image = true
	} else {
		wishObject.Image = false
	}

	wishlistCollabs, err := database.GetWishlistCollaboratorsFromWishlist(wish.WishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist collaborator from database. Error: " + err.Error())
		return models.WishObject{}, errors.New("Failed to get wishlist from database.")
	}

	wishlistCollabObjects, err := ConvertWishlistCollaboratorsToWishlistCollaboratorsObjects(wishlistCollabs)
	if err != nil {
		logger.Log.Error("Failed to convert wishlist collaborators to objects. Error: " + err.Error())
		return models.WishObject{}, errors.New("Failed to convert wishlist collaborators to objects.")
	}

	// Whoever may change the wish on this list never sees its claims.
	requesterCanEdit := false
	if requestUserID != nil {
		if wish.OwnerID == *requestUserID {
			wishClaimObject = []models.WishClaimObject{}
		}

		if wishlistOwnerUser.ID == *requestUserID {
			wishClaimObject = []models.WishClaimObject{}
			requesterCanEdit = true
		}

		for _, wishCollaborator := range wishlistCollabObjects {
			if wishCollaborator.User.ID == *requestUserID {
				wishClaimObject = []models.WishClaimObject{}
				requesterCanEdit = true
			}
		}
	}

	// With hidden claimers, others only learn that a wish is claimed: the
	// claimer's ID would name them through the member list. Someone on a
	// claim made through another of the wish's lists is hidden the same way
	// when they can't see this one, or its viewers would learn who they are
	// through a list they don't share. Each person on a claim is judged on
	// their own, and the viewer keeps their own ID, so they can tell they're
	// on it.
	hideAllClaimers := wishlist.HideClaimers != nil && *wishlist.HideClaimers
	shown := map[uuid.UUID]models.UserMinimal{}
	mask := func(claimer models.UserMinimal) (models.UserMinimal, error) {
		if masked, ok := shown[claimer.ID]; ok {
			return masked, nil
		}
		hide := hideAllClaimers
		if !hide {
			claimerCanView, err := userCanViewWishlist(claimer.ID, wishlist.ID)
			if err != nil {
				return models.UserMinimal{}, err
			}
			hide = !claimerCanView
		}
		masked := claimer
		if hide {
			masked = models.UserMinimal{FirstName: "Hidden", LastName: "User"}
			if requestUserID != nil && claimer.ID == *requestUserID {
				masked.ID = *requestUserID
			}
		}
		shown[claimer.ID] = masked
		return masked, nil
	}
	for i := range wishClaimObject {
		organizer, err := mask(wishClaimObject[i].User)
		if err != nil {
			logger.Log.Error("Failed to check whether a claimer of wish '" + wish.ID.String() + "' can see its wishlist. Returning. Error: " + err.Error())
			return models.WishObject{}, err
		}
		wishClaimObject[i].User = organizer
		participants := make([]models.UserMinimal, 0, len(wishClaimObject[i].Participants))
		for _, participant := range wishClaimObject[i].Participants {
			masked, err := mask(participant)
			if err != nil {
				logger.Log.Error("Failed to check whether a claimer of wish '" + wish.ID.String() + "' can see its wishlist. Returning. Error: " + err.Error())
				return models.WishObject{}, err
			}
			participants = append(participants, masked)
		}
		wishClaimObject[i].Participants = participants
	}

	wishObject.Wishlists = []models.WishlistMinimal{}
	if requesterCanEdit {
		wishObject.Wishlists, wishObject.WishlistCount, wishObject.EditableEverywhere, err = describeWishPlacements(wish.ID, *requestUserID)
		if err != nil {
			logger.Log.Error("Failed to get the wishlists of wish '" + wish.ID.String() + "'. Returning. Error: " + err.Error())
			return models.WishObject{}, err
		}
	}

	wishObject.CreatedAt = wish.CreatedAt
	wishObject.DeletedAt = wish.DeletedAt
	wishObject.Enabled = wish.Enabled
	wishObject.ID = wish.ID
	wishObject.Name = wish.Name
	wishObject.Note = wish.Note
	wishObject.Owner = ownerProfile
	wishObject.WishlistOwner = wishlistOwnerUser
	wishObject.WishClaim = wishClaimObject
	wishObject.URL = wish.URL
	wishObject.Price = wish.Price
	wishObject.UpdatedAt = wish.UpdatedAt
	wishObject.WishlistID = wish.WishlistID
	wishObject.WishClaimable = *wishlist.Claimable
	wishObject.Collaborators = wishlistCollabObjects
	wishObject.Currency = config.ConfigFile.PoenskelistenCurrency
	wishObject.CurrencyPadding = config.ConfigFile.PoenskelistenCurrencyPad
	wishObject.CurrencyLeft = config.ConfigFile.PoenskelistenCurrencyLeft

	// Attach the wish category, if the wish belongs to one
	if wish.CategoryID != nil {
		category, err := database.GetWishCategoryByID(*wish.CategoryID)
		if err != nil {
			logger.Log.Warn("Failed to get category for wish '" + wish.ID.String() + "'. Skipping category. Error: " + err.Error())
		} else if category != nil {
			wishObject.Category = &models.WishCategoryObject{
				GormModel:  category.GormModel,
				Name:       category.Name,
				WishlistID: category.WishlistID,
				SortOrder:  category.SortOrder,
			}
		}
	}

	return wishObject, nil

}

func ConvertWishesToWishObjects(wishes []models.Wish, requestUserID *uuid.UUID) ([]models.WishObject, error) {

	wishObjects := []models.WishObject{}

	for _, wish := range wishes {

		wishObject, err := ConvertWishToWishObject(wish, requestUserID)
		if err != nil {
			logger.Log.Warn("Failed to convert wish '" + wish.ID.String() + "' to wish object. Skipping. Error: " + err.Error())
			continue
		}

		wishObjects = append(wishObjects, wishObject)

	}

	return wishObjects, nil

}

// RegisterWish creates a wish on the wishlist in the "wishlist" query, and
// also on any of the same owner's wishlists in the body's also_wishlist_ids
// that the caller may change, with no category there.
func RegisterWish(context *gin.Context) {
	wishlistIDString, okay := context.GetQuery("wishlist")
	if !okay {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get wishlist from request."})
		context.Abort()
		return
	}

	var wish models.WishCreationRequest
	var wishDB models.Wish

	if !bindJSON(context, &wish) {
		return
	}
	if (wish.CategoryID != nil && utilities.HasNilID(*wish.CategoryID)) || utilities.HasNilID(wish.AlsoWishlistIDs...) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishlistID, err := utilities.ParseID(wishlistIDString)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlistID, userID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	}

	ownsWishlist, err := database.VerifyUserOwnershipToWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	} else if !ownsWishlist && !collaborationStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	}

	if len(wish.Name) < 5 || wish.Name == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The name of the wish must be five or more letters."})
		context.Abort()
		return
	}

	uniqueWishName, err := database.VerifyUniqueWishNameInWishlist(wish.Name, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify unique wishlist name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique wishlist name."})
		context.Abort()
		return
	} else if !uniqueWishName {
		context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wish with that name in this wishlist."})
		context.Abort()
		return
	}

	if wish.URL != "" && !IsValidWishURL(wish.URL) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL given."})
		context.Abort()
		return
	}

	alsoWishlistIDs, ok := checkAlsoWishlists(context, userID, wishlistID, wish.Name, wish.AlsoWishlistIDs)
	if !ok {
		return
	}

	// Decoded before anything is written, so a refused image leaves no wish
	// behind.
	var wishImage image.Image
	if wish.Image != "" {
		wishImage, err = decodeImageUpload(context.Request.Context(), userID, wish.Image)
		if err != nil {
			respondImageUploadError(context, err)
			return
		}
	}

	// Resolve the requested category (existing, inline-new, or none)
	categoryID, categoryUserError, err := ResolveWishCategoryForWish(wishlistID, userID, wish.CategoryID, wish.CategoryName)
	if err != nil {
		logger.Log.Error("Failed to resolve wish category. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve wish category."})
		context.Abort()
		return
	} else if categoryUserError != "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": categoryUserError})
		context.Abort()
		return
	}

	wishDB.OwnerID = userID
	wishDB.WishlistID = wishlistID
	wishDB.Name = wish.Name
	wishDB.Note = wish.Note
	wishDB.URL = wish.URL
	wishDB.Price = wish.Price
	wishDB.CategoryID = categoryID
	wishDB.ID = uuid.New()

	_, err = database.CreateWishOnWishlists(wishDB, alsoWishlistIDs)
	if err != nil {
		logger.Log.Error("Failed to create wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create wishlist."})
		context.Abort()
		return
	}

	if wishImage != nil {
		err = storeImage(wishImageDir, wishDB.ID, wishImage)
		if err != nil {
			logger.Log.Error("Failed to save wish image. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save wish image."})
			context.Abort()
			return
		}
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistID, userID)
	if !ok {
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Wish saved.", "wishes": wishObjects})
}

// checkAlsoWishlists checks the other wishlists a new wish is to be shown
// on, by the rules for putting a wish on another list (AddWishToWishlist):
// the caller may change each one, it has the same owner as the wishlist the
// wish is created on, and the name is free there. It returns them without
// repeats or that wishlist, and has answered the request when ok is false.
func checkAlsoWishlists(context *gin.Context, userID uuid.UUID, wishlistID uuid.UUID, name string, requested []uuid.UUID) (wishlistIDs []uuid.UUID, ok bool) {
	if len(requested) == 0 {
		return nil, true
	}

	ownerID, err := database.GetWishlistOwner(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist owner. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist owner."})
		context.Abort()
		return nil, false
	}

	seen := map[uuid.UUID]bool{wishlistID: true}
	for _, otherID := range requested {
		if seen[otherID] {
			continue
		}
		seen[otherID] = true

		canEdit, err := userCanEditWishlist(userID, otherID)
		if err != nil {
			logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
			context.Abort()
			return nil, false
		} else if !canEdit {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of that wishlist."})
			context.Abort()
			return nil, false
		}

		otherOwnerID, err := database.GetWishlistOwner(otherID)
		if errors.Is(err, database.ErrWishlistNotFound) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
			context.Abort()
			return nil, false
		} else if err != nil {
			logger.Log.Error("Failed to get wishlist owner. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist owner."})
			context.Abort()
			return nil, false
		} else if otherOwnerID != ownerID {
			context.JSON(http.StatusBadRequest, gin.H{"error": "A wish can only be on wishlists with the same owner."})
			context.Abort()
			return nil, false
		}

		uniqueWishName, err := database.VerifyUniqueWishNameInWishlist(name, otherID)
		if err != nil {
			logger.Log.Error("Failed to verify wish name. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wish name."})
			context.Abort()
			return nil, false
		} else if !uniqueWishName {
			context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wish with that name in that wishlist."})
			context.Abort()
			return nil, false
		}

		wishlistIDs = append(wishlistIDs, otherID)
	}
	return wishlistIDs, true
}

// GetNewWishPlacementOptions lists the wishlists a new wish on this one could
// also be shown on: its owner's lists the caller may change.
func GetNewWishPlacementOptions(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishlistID, err := utilities.ParseID(context.Param("wishlist_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	canEdit, err := userCanEditWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !canEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	}

	wishlistFound, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return
	} else if !wishlistFound {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	}

	options, _, err := wishPlacementOptions(userID, []models.Wishlist{wishlist})
	if err != nil {
		logger.Log.Error("Failed to get the wishlists for the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists for the wish."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Wishlists retrieved.", "wishlists": options})
}

// DeleteWish deletes a wish from every wishlist it is on, which takes the
// right to change it on all of them. Someone who may only change it on some
// removes it from those instead (RemoveWishFromWishlist). The answer lists
// the wishes left on the wishlist in the optional "wishlist" query, or on the
// wish's first wishlist.
func DeleteWish(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	requestedWishlistID, err := optionalQueryID(context, "wishlist")
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return
	} else if wish == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists of the wish."})
		context.Abort()
		return
	}

	editsAll, editsAny, err := wishEditRights(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !editsAny {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	} else if !editsAll {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This wish is also on wishlists you can't change. Remove it from this wishlist instead."})
		context.Abort()
		return
	}

	// Checked before the delete, so a wishlist the wish isn't on can't be
	// used to read another list's wishes.
	answerWishlist := wishlists[0]
	if requestedWishlistID != nil {
		var found bool
		answerWishlist, found = findWishlist(wishlists, *requestedWishlistID)
		if !found {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
			context.Abort()
			return
		}
	}

	if err := DeleteWishEverywhere(wish); err != nil {
		logger.Log.Error("Failed to delete wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete wish."})
		context.Abort()
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, answerWishlist.ID, userID)
	if !ok {
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Wish deleted.", "wishes": wishObjects})

	// Whoever claimed the wish is told by e-mail, after the answer and whether
	// or not it was claimed, so how long a delete takes says nothing about it.
	NotifyWishDeleted(*wish, wishlists, nil)
}

// DeleteWishEverywhere disables a wish, which takes it off every wishlist
// at once, and tidies up after it: categories it leaves empty and its
// image. The web app and the MCP server's delete_wish both delete through
// it. Only failing to disable the wish is returned; the rest is logged.
func DeleteWishEverywhere(wish *models.Wish) error {
	placements, err := database.GetWishPlacements(wish.ID)
	if err != nil {
		return err
	}

	// Deleting disables the wish, so its claims and history stay behind for
	// the claimer notification.
	wish.Enabled = false
	*wish, err = database.UpdateWishInDB(*wish)
	if err != nil {
		return err
	}

	for _, placement := range placements {
		if placement.CategoryID != nil {
			CleanupWishCategoryIfEmpty(*placement.CategoryID)
		}
	}

	if err := DeleteWishImage(wish.ID); err != nil {
		logger.Log.Error("Failed to delete image of deleted wish. Error: " + err.Error())
	}
	return nil
}

// GetWishPlacementOptions lists the wishlists a wish is on and the ones it
// could be put on: its owner's lists the caller may change.
func GetWishPlacementOptions(context *gin.Context) {
	userID, wish, wishlists, ok := loadWishForPlacementChange(context)
	if !ok {
		return
	}

	respondWishPlacementOptions(context, http.StatusOK, "Wishlists retrieved.", userID, wish.ID, wishlists)
}

// AddWishToWishlist puts a wish on another of its owner's wishlists, with no
// category there. It takes the right to change the wish on a list it is
// already on and on the new one.
func AddWishToWishlist(context *gin.Context) {
	userID, wish, wishlists, ok := loadWishForPlacementChange(context)
	if !ok {
		return
	}

	wishlistID, err := utilities.ParseID(context.Param("wishlist_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	canEdit, err := userCanEditWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !canEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of that wishlist."})
		context.Abort()
		return
	}

	wishlistFound, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return
	} else if !wishlistFound {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	}

	// Every list a wish is on has one owner, so whoever may change one of
	// them can't spread a wish onto someone else's lists.
	if wishlist.OwnerID != wishlists[0].OwnerID {
		context.JSON(http.StatusBadRequest, gin.H{"error": "A wish can only be on wishlists with the same owner."})
		context.Abort()
		return
	}

	if _, placed := findWishlist(wishlists, wishlistID); placed {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish is already on that wishlist."})
		context.Abort()
		return
	}

	uniqueWishName, err := database.VerifyUniqueWishNameInWishlist(wish.Name, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wish name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wish name."})
		context.Abort()
		return
	} else if !uniqueWishName {
		context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wish with that name in that wishlist."})
		context.Abort()
		return
	}

	err = database.AddWishToWishlist(wish.ID, wishlistID, nil)
	if errors.Is(err, database.ErrWishAlreadyOnWishlist) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish is already on that wishlist."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to add wish to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to add wish to wishlist."})
		context.Abort()
		return
	}

	respondWishPlacementOptions(context, http.StatusCreated, "Wish added to wishlist.", userID, wish.ID, append(wishlists, wishlist))
}

// RemoveWishFromWishlist takes a wish off one wishlist, which only takes the
// right to change the wish there. Taking it off its last wishlist deletes it.
func RemoveWishFromWishlist(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	wishlistID, err := utilities.ParseID(context.Param("wishlist_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	canEdit, err := userCanEditWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !canEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	}

	wish, err := database.GetWishOnWishlist(wishID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return
	} else if wish == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
		context.Abort()
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists of the wish."})
		context.Abort()
		return
	}
	wishlist, found := findWishlist(wishlists, wishlistID)
	if !found {
		// Deleted between the two lookups.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
		context.Abort()
		return
	}

	if len(wishlists) == 1 {
		if err := DeleteWishEverywhere(wish); err != nil {
			logger.Log.Error("Failed to delete wish. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete wish."})
			context.Abort()
			return
		}
		context.JSON(http.StatusOK, gin.H{"message": "Wish deleted.", "wish_deleted": true, "wishlists": []models.WishPlacementObject{}, "hidden_wishlists": 0})
		NotifyWishDeleted(*wish, wishlists, nil)
		return
	}

	err = database.RemoveWishFromWishlist(wishID, wishlistID)
	if errors.Is(err, database.ErrWishNotOnWishlist) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to remove wish from wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove wish from wishlist."})
		context.Abort()
		return
	}

	if wish.CategoryID != nil {
		CleanupWishCategoryIfEmpty(*wish.CategoryID)
	}

	remaining := []models.Wishlist{}
	for _, other := range wishlists {
		if other.ID != wishlistID {
			remaining = append(remaining, other)
		}
	}

	// The caller may have no rights on the lists the wish is still on, and
	// then has no picker to show.
	editsAny := false
	for _, other := range remaining {
		canEditOther, err := userCanEditWishlist(userID, other.ID)
		if err != nil {
			logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
			context.Abort()
			return
		} else if canEditOther {
			editsAny = true
			break
		}
	}

	if editsAny {
		respondWishPlacementOptions(context, http.StatusOK, "Wish removed from wishlist.", userID, wishID, remaining)
	} else {
		context.JSON(http.StatusOK, gin.H{"message": "Wish removed from wishlist.", "wish_deleted": false, "wishlists": []models.WishPlacementObject{}, "hidden_wishlists": 0})
	}

	// Claimers who could only see the wish here have lost sight of it.
	NotifyWishDeleted(*wish, []models.Wishlist{wishlist}, remaining)
}

// loadWishForPlacementChange reads the wish in the request and its
// wishlists, and checks the caller may change it on at least one of them.
// It has answered the request when ok is false.
func loadWishForPlacementChange(context *gin.Context) (userID uuid.UUID, wish *models.Wish, wishlists []models.Wishlist, ok bool) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	}

	wish, err = database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	} else if wish == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	}

	wishlists, err = database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists of the wish."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	}

	_, editsAny, err := wishEditRights(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	} else if !editsAny {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return uuid.Nil, nil, nil, false
	}

	return userID, wish, wishlists, true
}

// respondWishPlacementOptions answers with the picker's wishlists for a wish
// on the given wishlists.
func respondWishPlacementOptions(context *gin.Context, status int, message string, userID uuid.UUID, wishID uuid.UUID, wishlists []models.Wishlist) {
	options, hidden, err := wishPlacementOptions(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists for the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists for the wish."})
		context.Abort()
		return
	}

	context.JSON(status, gin.H{"message": message, "wish_id": wishID, "wish_deleted": false, "wishlists": options, "hidden_wishlists": hidden})
}

// wishPlacementOptions lists the owner's wishlists the user may change,
// marking the ones the wish is on, plus those it is on that the user can't
// change but can see. hidden counts the lists it is on that the user can't
// see: the picker says they exist without naming them.
func wishPlacementOptions(userID uuid.UUID, wishlists []models.Wishlist) (options []models.WishPlacementObject, hidden int, err error) {
	options = []models.WishPlacementObject{}
	if len(wishlists) == 0 {
		return options, 0, nil
	}

	placed := map[uuid.UUID]bool{}
	for _, wishlist := range wishlists {
		placed[wishlist.ID] = true
	}

	ownerLists, err := database.GetOwnedWishlists(wishlists[0].OwnerID)
	if err != nil {
		return nil, 0, err
	}

	for _, wishlist := range ownerLists {
		canEdit, err := userCanEditWishlist(userID, wishlist.ID)
		if err != nil {
			return nil, 0, err
		}

		visible := canEdit
		if !visible && placed[wishlist.ID] {
			visible, err = userCanViewWishlist(userID, wishlist.ID)
			if err != nil {
				return nil, 0, err
			}
		}

		if visible {
			options = append(options, models.WishPlacementObject{ID: wishlist.ID, Name: wishlist.Name, Placed: placed[wishlist.ID], CanEdit: canEdit})
		} else if placed[wishlist.ID] {
			hidden++
		}
	}

	return options, hidden, nil
}

// describeWishPlacements is what a wish shows someone who may change it on
// the list it is shown on: the wish's wishlists they can see, how many it
// is on in all, and whether they may change it on every one of them.
func describeWishPlacements(wishID uuid.UUID, userID uuid.UUID) (visible []models.WishlistMinimal, count int, editsAll bool, err error) {
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		return nil, 0, false, err
	}

	visible = []models.WishlistMinimal{}
	editsAll = len(wishlists) > 0
	for _, wishlist := range wishlists {
		canEdit, err := userCanEditWishlist(userID, wishlist.ID)
		if err != nil {
			return nil, 0, false, err
		}
		canView := canEdit
		if !canView {
			editsAll = false
			canView, err = userCanViewWishlist(userID, wishlist.ID)
			if err != nil {
				return nil, 0, false, err
			}
		}
		if canView {
			visible = append(visible, models.WishlistMinimal{ID: wishlist.ID, Name: wishlist.Name})
		}
	}

	return visible, len(wishlists), editsAll, nil
}

// userCanEditWishlist is who may change the wishes on a live wishlist: its
// owner and its collaborators. Both checks only match an enabled wishlist.
func userCanEditWishlist(userID uuid.UUID, wishlistID uuid.UUID) (bool, error) {
	owns, err := database.VerifyUserOwnershipToWishlist(userID, wishlistID)
	if err != nil || owns {
		return owns, err
	}
	return database.VerifyWishlistCollaboratorToWishlist(wishlistID, userID)
}

// wishEditRights reports whether the user may change a wish on every one of
// its wishlists, which changing what all of them show (its name, note, link,
// price and image) or deleting it takes, and whether on at least one.
func wishEditRights(userID uuid.UUID, wishlists []models.Wishlist) (editsAll bool, editsAny bool, err error) {
	editsAll = len(wishlists) > 0
	for _, wishlist := range wishlists {
		canEdit, err := userCanEditWishlist(userID, wishlist.ID)
		if err != nil {
			return false, false, err
		}
		if canEdit {
			editsAny = true
		} else {
			editsAll = false
		}
	}
	return editsAll, editsAny, nil
}

// findWishlist returns the wishlist with the given ID among wishlists.
func findWishlist(wishlists []models.Wishlist, wishlistID uuid.UUID) (models.Wishlist, bool) {
	for _, wishlist := range wishlists {
		if wishlist.ID == wishlistID {
			return wishlist, true
		}
	}
	return models.Wishlist{}, false
}

// pickWishlistForWish returns the wishlist a request about a wish is about:
// the requested one, which the wish must be on, or else the first of the
// wish's wishlists the user can see, or its first one, so the caller's
// access check refuses a user who can see none of them as it always has.
// found is false when the wish isn't on the requested list or on any.
func pickWishlistForWish(userID uuid.UUID, wishlists []models.Wishlist, requested *uuid.UUID) (wishlist models.Wishlist, found bool, err error) {
	if requested != nil {
		wishlist, found = findWishlist(wishlists, *requested)
		return wishlist, found, nil
	}

	for _, wishlist := range wishlists {
		canView, err := userCanViewWishlist(userID, wishlist.ID)
		if err != nil {
			return models.Wishlist{}, false, err
		} else if canView {
			return wishlist, true, nil
		}
	}
	if len(wishlists) > 0 {
		return wishlists[0], true, nil
	}
	return models.Wishlist{}, false, nil
}

// wishesOnWishlistForResponse returns the wishes on a wishlist as the user
// sees them, newest first, for the answer to a change. It has answered the
// request when ok is false.
func wishesOnWishlistForResponse(context *gin.Context, wishlistID uuid.UUID, userID uuid.UUID) (wishObjects []models.WishObject, ok bool) {
	_, wishes, err := database.GetWishesFromWishlist(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishes from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishes from database."})
		context.Abort()
		return nil, false
	}

	wishObjects, err = ConvertWishesToWishObjects(wishes, &userID)
	if err != nil {
		logger.Log.Error("Failed to convert wishes to wish objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wishes to wish objects."})
		context.Abort()
		return nil, false
	}

	sort.Slice(wishObjects, func(i, j int) bool {
		return wishObjects[j].CreatedAt.Before(wishObjects[i].CreatedAt)
	})
	return wishObjects, true
}

// NotifyWishDeleted e-mails, in the background and only when e-mail is set
// up, whoever claimed a wish that was taken off the wishlists in from and is
// no longer on any of remaining that they can see. Every way of deleting a
// wish or taking it off a list (the web app and the MCP server's
// delete_wish) calls it, so claimers are always told.
func NotifyWishDeleted(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist) {
	if config.ConfigFile.SMTPEnabled {
		go deletedWishNotifier(wish, from, remaining)
	}
}

// deletedWishNotifier is called once a wish is deleted; tests replace it.
var deletedWishNotifier = notifyDeletedWishClaimers

// notifyDeletedWishClaimers e-mails everyone on a claim of a deleted wish. It reads
// the claims itself: a wish converted for no one in particular hides the
// claimers of a list with hidden claimers. Each claimer is told about a
// claimable list in from that they can see, so the e-mail never names a
// list they can't, and nobody who still sees the wish elsewhere is told.
func notifyDeletedWishClaimers(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist) {
	claims, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to get the claims of a deleted wish. Error: " + err.Error())
		return
	} else if len(claims) == 0 {
		return
	}

	wishObject := models.WishObject{Name: wish.Name}
	for _, wishClaim := range claims {
		for _, participant := range wishClaim.Participants {
			notifyDeletedWishClaimer(participant.ID, wishObject, from, remaining)
		}
	}
}

// notifyDeletedWishClaimer e-mails one person on a claim of a deleted wish,
// unless they still see it on a list in remaining.
func notifyDeletedWishClaimer(claimerID uuid.UUID, wishObject models.WishObject, from []models.Wishlist, remaining []models.Wishlist) {
	stillSeen, err := firstWishlistUserCanView(claimerID, remaining, false)
	if err != nil {
		logger.Log.Error("Failed to check what the claimer of a deleted wish can see. Error: " + err.Error())
		return
	} else if stillSeen != nil {
		return
	}

	wishlist, err := firstWishlistUserCanView(claimerID, from, true)
	if err != nil {
		logger.Log.Error("Failed to check what the claimer of a deleted wish can see. Error: " + err.Error())
		return
	} else if wishlist == nil {
		return
	}

	claimer, err := database.GetAllUserInformation(claimerID)
	if err != nil {
		logger.Log.Error("Failed to get the claimer of a deleted wish. Error: " + err.Error())
		return
	}
	wishlistObject := models.WishlistUser{GormModel: models.GormModel{ID: wishlist.ID}, Name: wishlist.Name}
	if err := utilities.SendSMTPDeletedClaimedWish(claimer, wishObject, wishlistObject); err != nil {
		logger.Log.Error("Failed to e-mail the claimer of a deleted wish. Error: " + err.Error())
	}
}

// firstWishlistUserCanView returns the first of wishlists the user can see,
// counting only claimable ones when claimableOnly is set, or nil.
func firstWishlistUserCanView(userID uuid.UUID, wishlists []models.Wishlist, claimableOnly bool) (*models.Wishlist, error) {
	for i := range wishlists {
		if claimableOnly && (wishlists[i].Claimable == nil || !*wishlists[i].Claimable) {
			continue
		}
		canView, err := userCanViewWishlist(userID, wishlists[i].ID)
		if err != nil {
			return nil, err
		} else if canView {
			return &wishlists[i], nil
		}
	}
	return nil, nil
}

// IsValidWishURL reports whether rawURL is safe to store as a wish link. The
// frontend hands the stored value to window.open, so anything other than an
// absolute http(s) URL with a host is refused: a javascript: (or data:, vbscript:,
// ...) URL would execute in the viewer's session when the link is clicked, and
// a value without a scheme would be resolved relative to the app's own origin.
func IsValidWishURL(rawURL string) bool {
	if strings.ContainsFunc(rawURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}

	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return false
	}

	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Host != "" && parsed.Hostname() != ""
}

// RegisterWishClaim claims a wish through one of its wishlists: the
// "wishlist_id" in the body, or else the first of the wish's lists the
// caller can see. A claim is on the wish, so it holds on every list the
// wish is on. With a wishlist_id, the answer lists that list's wishes.
func RegisterWishClaim(context *gin.Context) {
	var wishClaimRequest models.WishClaimCreationRequest

	if !bindJSON(context, &wishClaimRequest) {
		return
	}
	if wishClaimRequest.WishlistID != nil && utilities.HasNilID(*wishClaimRequest.WishlistID) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	wishlists, wishlistObject, ok := wishlistForClaim(context, userID, wishID, wishClaimRequest.WishlistID)
	if !ok {
		return
	}

	wishlistOwnership, err := database.VerifyUserOwnershipToWishlist(userID, wishlistObject.ID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	}

	wishlistMembership, err := database.VerifyUserMembershipToGroupMembershipToWishlist(userID, wishlistObject.ID)
	if err != nil {
		logger.Log.Error("Failed to verify membership to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to wishlist."})
		context.Abort()
		return
	}

	// The owner is refused before the claim is looked at, so the answer says
	// nothing about it; being in one of the list's groups doesn't change that.
	if wishlistOwnership {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot claim wishes on your own wishlist."})
		context.Abort()
		return
	} else if !wishlistMembership {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of, or an owner of this wishlist group."})
		context.Abort()
		return
	}

	// A collaborator on any of the wish's lists helps manage it and is kept
	// from seeing its claims there, so they can't claim it through another.
	for _, wishlist := range wishlists {
		collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlist.ID, userID)
		if err != nil {
			logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
			context.Abort()
			return
		} else if collaborationStatus {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot claim wishes on wishlists where you are a collaborator."})
			context.Abort()
			return
		}
	}

	ownsWish, err := database.VerifyUserOwnershipToWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	} else if ownsWish {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot claim your own wish."})
		context.Abort()
		return
	}

	var wishClaim models.WishClaim
	wishClaim.UserID = userID
	wishClaim.WishID = wishID
	wishClaim.Quantity = 1
	wishClaim.ID = uuid.New()

	// Whether the wish is free is only known under the claim's lock, so the
	// claim is simply attempted.
	_, err = database.CreateWishClaimInDB(wishClaim)
	if errors.Is(err, database.ErrWishAlreadyClaimed) || errors.Is(err, database.ErrAlreadyOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Wish is already claimed."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to create claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create claim."})
		context.Abort()
		return
	}

	if wishClaimRequest.WishlistID == nil {
		context.JSON(http.StatusCreated, gin.H{"message": "Wish claimed."})
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistObject.ID, userID)
	if !ok {
		return
	}
	context.JSON(http.StatusCreated, gin.H{"message": "Wish claimed.", "wishes": wishObjects})
}

// RemoveWishClaim takes back the caller's claim on a wish, through one of
// its wishlists as RegisterWishClaim picks it.
func RemoveWishClaim(context *gin.Context) {
	var wishClaimRequest models.WishClaimCreationRequest

	if !bindJSON(context, &wishClaimRequest) {
		return
	}
	if wishClaimRequest.WishlistID != nil && utilities.HasNilID(*wishClaimRequest.WishlistID) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	_, wishlistObject, ok := wishlistForClaim(context, userID, wishID, wishClaimRequest.WishlistID)
	if !ok {
		return
	}

	wishlistOwnership, err := database.VerifyUserOwnershipToWishlist(userID, wishlistObject.ID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	}

	wishlistMembership, err := database.VerifyUserMembershipToGroupMembershipToWishlist(userID, wishlistObject.ID)
	if err != nil {
		logger.Log.Error("Failed to verify membership to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to wishlist."})
		context.Abort()
		return
	}

	if !wishlistOwnership && !wishlistMembership {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of, or an owner of this wishlist group."})
		context.Abort()
		return
	}

	collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlistObject.ID, userID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	} else if collaborationStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot unclaim wishes on wishlists where you are a collaborator."})
		context.Abort()
		return
	}

	err = database.LeaveWishClaim(wishID, userID)
	if errors.Is(err, database.ErrWishClaimNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot unclaim a wish you haven't claimed."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to delete claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete claim."})
		context.Abort()
		return
	}

	if wishClaimRequest.WishlistID == nil {
		context.JSON(http.StatusOK, gin.H{"message": "Wish unclaimed."})
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistObject.ID, userID)
	if !ok {
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Wish unclaimed.", "wishes": wishObjects})
}

// wishlistForClaim returns a wish's wishlists and the one a claim or unclaim
// goes through, which must be claimable. It has answered the request when ok
// is false.
func wishlistForClaim(context *gin.Context, userID uuid.UUID, wishID uuid.UUID, requested *uuid.UUID) (wishlists []models.Wishlist, wishlist models.Wishlist, ok bool) {
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return nil, models.Wishlist{}, false
	}

	wishlist, found, err := pickWishlistForWish(userID, wishlists, requested)
	if err != nil {
		logger.Log.Error("Failed to verify access to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access to wishlist."})
		context.Abort()
		return nil, models.Wishlist{}, false
	} else if !found {
		context.JSON(http.StatusNotFound, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return nil, models.Wishlist{}, false
	} else if wishlist.Claimable == nil || !*wishlist.Claimable {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Wishes in the wishlist are not marked as claimable."})
		context.Abort()
		return nil, models.Wishlist{}, false
	}

	return wishlists, wishlist, true
}

// APIUpdateWish changes a wish as shown on one of its wishlists: the one in
// the optional "wishlist" query, or else its first. The category is that
// list's, so changing it only takes the right to change the wish there. The
// rest (name, note, link, price and image) shows on every list the wish is
// on, so changing it takes the right to change the wish on all of them.
func APIUpdateWish(context *gin.Context) {
	var wish models.WishUpdateRequest

	if !bindJSON(context, &wish) {
		return
	}
	if wish.CategoryID != nil && utilities.HasNilID(*wish.CategoryID) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	requestedWishlistID, err := optionalQueryID(context, "wishlist")
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists of the wish."})
		context.Abort()
		return
	} else if len(wishlists) == 0 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	}

	wishlist := wishlists[0]
	if requestedWishlistID != nil {
		var found bool
		wishlist, found = findWishlist(wishlists, *requestedWishlistID)
		if !found {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
			context.Abort()
			return
		}
	}

	editsAll, _, err := wishEditRights(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	}

	canEdit, err := userCanEditWishlist(userID, wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !canEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	}

	wishOriginal, err := database.GetWishOnWishlist(wishID, wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to get wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return
	} else if wishOriginal == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	}

	changesSharedFields := wish.Name != wishOriginal.Name || wish.URL != wishOriginal.URL || wish.Note != wishOriginal.Note ||
		!samePrice(wish.Price, wishOriginal.Price) || wish.Image != "" || wish.ImageDelete
	if changesSharedFields && !editsAll {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This wish is also on wishlists you can't change, so only its category can be changed here."})
		context.Abort()
		return
	}

	if wish.Name != wishOriginal.Name {
		if len(wish.Name) < 5 || wish.Name == "" {
			context.JSON(http.StatusBadRequest, gin.H{"error": "The name of the wish must be five or more letters."})
			context.Abort()
			return
		}

		for _, other := range wishlists {
			uniqueWishName, err := database.VerifyUniqueWishNameInWishlistExcludingWish(wish.Name, other.ID, wishOriginal.ID)
			if err != nil {
				logger.Log.Error("Failed to verify wish name. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wish name."})
				context.Abort()
				return
			} else if !uniqueWishName {
				context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wish with that name in this wishlist."})
				context.Abort()
				return
			}
		}

		wishOriginal.Name = wish.Name
	}

	if wish.URL != wishOriginal.URL {
		if wish.URL != "" && !IsValidWishURL(wish.URL) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL given."})
			context.Abort()
			return
		}

		wishOriginal.URL = wish.URL
	}

	wishOriginal.Note = wish.Note
	wishOriginal.Price = wish.Price

	var wishImage image.Image
	if wish.Image != "" && !wish.ImageDelete {
		wishImage, err = decodeImageUpload(context.Request.Context(), userID, wish.Image)
		if err != nil {
			respondImageUploadError(context, err)
			return
		}
	}

	// Resolve the requested category (existing, inline-new, or none) and remember
	// the previous one so it can be cleaned up if it ends up empty.
	previousCategoryID := wishOriginal.CategoryID
	categoryID, categoryUserError, err := ResolveWishCategoryForWish(wishlist.ID, userID, wish.CategoryID, wish.CategoryName)
	if err != nil {
		logger.Log.Error("Failed to resolve wish category. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve wish category."})
		context.Abort()
		return
	} else if categoryUserError != "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": categoryUserError})
		context.Abort()
		return
	}
	wishOriginal.CategoryID = categoryID

	if wishImage != nil {
		err = storeImage(wishImageDir, wishID, wishImage)
		if err != nil {
			logger.Log.Error("Failed to save wish image. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save wish image."})
			context.Abort()
			return
		}
	} else if wish.ImageDelete {
		err = DeleteWishImage(wishID)
		if err != nil {
			logger.Log.Error("Failed to delete wish image. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to deletes wish image."})
			context.Abort()
			return
		}
	}

	*wishOriginal, err = database.UpdateWishInDB(*wishOriginal)
	if err != nil {
		logger.Log.Error("Failed to update wish in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update wish in database."})
		context.Abort()
		return
	}

	// If the wish moved out of its previous category, clean it up when empty.
	if previousCategoryID != nil && (wishOriginal.CategoryID == nil || *previousCategoryID != *wishOriginal.CategoryID) {
		CleanupWishCategoryIfEmpty(*previousCategoryID)
	}

	wishObject, err := ConvertWishToWishObject(*wishOriginal, &userID)
	if err != nil {
		logger.Log.Error("Failed to convert wish to wish object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wish to wish object."})
		context.Abort()
		return
	}

	// Return the whole wish list too, so the frontend can re-render with the
	// updated category grouping rather than splicing a single wish in place.
	wishObjects, ok := wishesOnWishlistForResponse(context, wishlist.ID, userID)
	if !ok {
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Wish updated.", "wish": wishObject, "wishes": wishObjects})
}

// samePrice reports whether two optional prices are equal: the request and
// the stored wish never share a pointer, so comparing those says nothing.
func samePrice(a *float64, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// APIGetWish returns a wish as shown on one of its wishlists the caller can
// see: the one in the optional "wishlist" query, or else the first.
func APIGetWish(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to parse header. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse header."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	requestedWishlistID, err := optionalQueryID(context, "wishlist")
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return
	}

	wishlist, found, err := pickWishlistForWish(userID, wishlists, requestedWishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify access to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access to wishlist."})
		context.Abort()
		return
	} else if !found {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	}

	canView, err := userCanViewWishlist(userID, wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to verify access to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access to wishlist."})
		context.Abort()
		return
	} else if !canView {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of, or an owner of this group."})
		context.Abort()
		return
	}

	wish, err := database.GetWishOnWishlist(wishID, wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to get wish from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish from database."})
		context.Abort()
		return
	} else if wish == nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "Failed to find wish in the database."})
		context.Abort()
		return
	}

	wishObject, err := ConvertWishToWishObject(*wish, &userID)
	if err != nil {
		logger.Log.Error("Failed to convert wish to wish object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wish to wish object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"wish": wishObject, "message": "Wish retrieved."})
}
