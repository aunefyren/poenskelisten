package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"image"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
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
	return convertWishToWishObject(wish, requestUserID, false)
}

// convertWishToWishObject is ConvertWishToWishObject, and with withPlan also
// fills in the plan on the viewer's own claim. The plan's people are masked
// here with everyone else on the claims, so whoever the claim shows as
// "Hidden User" keeps what they pay but not their ID.
func convertWishToWishObject(wish models.Wish, requestUserID *uuid.UUID, withPlan bool) (models.WishObject, error) {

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

	// Whoever may change the wish on this list never sees its claims. Having
	// added the wish doesn't count: someone no longer on any of its lists, such
	// as a removed collaborator, sees and claims it like anyone else.
	requesterCanEdit := false
	if requestUserID != nil {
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

	// Whoever manages another of the wish's lists is kept from its claims
	// here too, and can't claim it: through a list they only view, they would
	// otherwise learn who is buying a wish they help manage.
	claimable := wishlist.Claimable != nil && *wishlist.Claimable
	if requestUserID != nil && !requesterCanEdit {
		managesAny, err := database.UserManagesAnyWishlistOfWish(*requestUserID, wish.ID)
		if err != nil {
			logger.Log.Error("Failed to check whether the viewer manages a wishlist of wish '" + wish.ID.String() + "'. Returning. Error: " + err.Error())
			return models.WishObject{}, err
		} else if managesAny {
			wishClaimObject = []models.WishClaimObject{}
			claimable = false
		}
	}

	// With hidden claimers, others only learn that a wish is claimed: the
	// claimer's ID would name them through the member list. People buying it
	// together still see each other, so they can work out who pays what. Someone
	// on a claim made through another of the wish's lists is hidden the same
	// way when they can't see this one, or its viewers would learn who they are
	// through a list they don't share; that holds even between people on the
	// same claim. Each person on a claim is judged on their own, and the viewer
	// keeps their own ID, so they can tell they're on it. A user is on at most
	// one live claim of a wish, so whether a claimer shares the viewer's
	// claim doesn't depend on which claim they appear on.
	hideAllClaimers := wishlist.HideClaimers != nil && *wishlist.HideClaimers
	coBuyers := map[uuid.UUID]bool{}
	if requestUserID != nil {
		for _, claim := range wishClaimObject {
			onIt := false
			for _, participant := range claim.Participants {
				onIt = onIt || participant.ID == *requestUserID
			}
			for _, participant := range claim.Participants {
				coBuyers[participant.ID] = coBuyers[participant.ID] || onIt
			}
		}
	}
	shown := map[uuid.UUID]models.UserMinimal{}
	var wishWishlists []models.Wishlist
	mask := func(claimer models.UserMinimal) (models.UserMinimal, error) {
		if masked, ok := shown[claimer.ID]; ok {
			return masked, nil
		}
		hide := hideAllClaimers && !coBuyers[claimer.ID]
		if !hide {
			claimerCanView, err := userCanViewWishlist(claimer.ID, wishlist.ID)
			if err != nil {
				return models.UserMinimal{}, err
			}
			hide = !claimerCanView
			// In the viewer's own plan, someone buying with them is named
			// when the two share any of the wish's lists: that list's page
			// names them to the viewer already, hidden claimers or not, as
			// co-buyers always see each other. The plan is shown through
			// one list, which one of them may not see.
			if hide && withPlan && coBuyers[claimer.ID] && requestUserID != nil && claimer.ID != *requestUserID {
				if wishWishlists == nil {
					wishWishlists, err = database.GetWishlistsByWishID(wish.ID)
					if err != nil {
						return models.UserMinimal{}, err
					}
				}
				shares, err := sharesWishlist(*requestUserID, claimer.ID, wishWishlists)
				if err != nil {
					return models.UserMinimal{}, err
				}
				hide = !shares
			}
		}
		masked := claimer
		if hide {
			// The frontend recognizes a hidden claimer by exactly this
			// name (claimPeople in web/js/wishlist.js): don't translate it.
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
		if withPlan && requestUserID != nil && claimHasParticipant(wishClaimObject[i], *requestUserID) {
			plan, err := maskedClaimPlan(wishClaimObject[i], mask)
			if err != nil {
				logger.Log.Error("Failed to get the plan of a claim of wish '" + wish.ID.String() + "'. Returning. Error: " + err.Error())
				return models.WishObject{}, err
			}
			wishClaimObject[i].Plan = &plan
		}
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
		wishObject.Wishlists, wishObject.WishlistCount, wishObject.EditableEverywhere, wishObject.Occasion, err = describeWishPlacements(wish.ID, *requestUserID)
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
	// Counted after the claims were emptied for whoever may change the wish.
	wishObject.Quantity = max(wish.Quantity, 1)
	for _, claim := range wishClaimObject {
		wishObject.ClaimedQuantity += claim.Quantity
	}
	wishObject.URL = wish.URL
	wishObject.Price = wish.Price
	wishObject.UpdatedAt = wish.UpdatedAt
	wishObject.WishlistID = wish.WishlistID
	wishObject.WishClaimable = claimable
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
// also on the wishlists in the body's also_wishlist_ids, with no category
// there. The caller owns the new wish, so those must be wishlists they own
// or collaborate on.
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

	quantity := 1
	if wish.Quantity != nil {
		if !ValidWishQuantity(*wish.Quantity) {
			context.JSON(http.StatusBadRequest, gin.H{"error": wishQuantityError(context)})
			context.Abort()
			return
		}
		quantity = *wish.Quantity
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
	wishDB.Quantity = quantity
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
// the caller, who owns the new wish, may change each one, and the name is
// free there. It returns them without
// repeats or that wishlist, and has answered the request when ok is false.
func checkAlsoWishlists(context *gin.Context, userID uuid.UUID, wishlistID uuid.UUID, name string, requested []uuid.UUID) (wishlistIDs []uuid.UUID, ok bool) {
	if len(requested) == 0 {
		return nil, true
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
// also be shown on: the lists the caller, who will own it, owns or
// collaborates on.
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

	// The caller owns the wish they are creating.
	options, _, err := wishPlacementOptions(userID, userID, []models.Wishlist{wishlist})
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

	// Deleting disables the wish; NotifyWishDeleted ends its claims.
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
// could be put on: the lists its owner owns or collaborates on that the
// caller may change.
func GetWishPlacementOptions(context *gin.Context) {
	userID, wish, wishlists, ok := loadWishForPlacementChange(context)
	if !ok {
		return
	}

	respondWishPlacementOptions(context, http.StatusOK, i18n.N("Wishlists retrieved."), userID, *wish, wishlists)
}

// AddWishToWishlist puts a wish on another wishlist its owner owns or
// collaborates on, with no category there. It takes the right to change the wish on a list it is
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

	// A wish only goes on wishlists its owner manages: their own, or shared
	// ones they collaborate on. Whoever else may change one of its lists
	// can't spread it onto lists that aren't its owner's wishes, where a
	// claim made for someone else would hold it on the owner's lists too.
	ownerCanEdit, err := userCanEditWishlist(wish.OwnerID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !ownerCanEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish's owner doesn't own or collaborate on that wishlist."})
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
	// Whoever owns or collaborates on the new list now manages the wish.
	releaseLostClaims(wish.ID)

	respondWishPlacementOptions(context, http.StatusCreated, i18n.N("Wish added to wishlist."), userID, *wish, append(wishlists, wishlist))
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
		respondWishPlacementOptions(context, http.StatusOK, i18n.N("Wish removed from wishlist."), userID, *wish, remaining)
	} else {
		context.JSON(http.StatusOK, gin.H{"message": "Wish removed from wishlist.", "wish_deleted": false, "wishlists": []models.WishPlacementObject{}, "hidden_wishlists": 0})
	}

	// Claimers who could only see the wish here have lost sight of it: they
	// come off their claims, which would otherwise hold on the lists the wish
	// is still on, and are told.
	released, err := releaseClaimsOfThoseWhoLostSight(wishID)
	if err != nil {
		logger.Log.Error("Failed to release the claims of those who lost sight of wish '" + wishID.String() + "'. Error: " + err.Error())
	}
	NotifyClaimsReleased(*wish, []models.Wishlist{wishlist}, remaining, released)
}

// TakeOverWish makes the caller, who owns the wishlist, the owner of a wish
// on it that someone else added and no longer manages there
// (POST /wishes/:wish_id/wishlists/:wishlist_id/take-over), usually a
// collaborator since removed. See takeOverWish for what that does. It
// answers with the list's wishes and the ID of the wish now the caller's.
func TakeOverWish(context *gin.Context) {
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

	owns, err := database.VerifyUserOwnershipToWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	} else if !owns {
		context.JSON(http.StatusForbidden, gin.H{"error": "Only the wishlist's owner can take over its wishes."})
		context.Abort()
		return
	}

	found, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return
	} else if !found {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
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
	} else if wish.OwnerID == userID {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish is already yours."})
		context.Abort()
		return
	}

	ownerCollaborates, err := database.VerifyWishlistCollaboratorToWishlist(wishlistID, wish.OwnerID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	} else if ownerCollaborates {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish's owner still collaborates on this wishlist."})
		context.Abort()
		return
	}

	taken, err := takeOverWish(userID, *wish, wishlist)
	if errors.Is(err, database.ErrWishNotOnWishlist) || errors.Is(err, database.ErrWishNotFound) {
		// Someone took it over, or took it off the list, in the meantime.
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wish is no longer on this wishlist as it was. Reload the page and try again."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to take over wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to take over the wish."})
		context.Abort()
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistID, userID)
	if !ok {
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Wish taken over.", "wish_id": taken.ID, "wishes": wishObjects})
}

// takeOverWish makes userID, the owner of wishlist, the owner of wish there.
// The caller has checked that the wish's owner no longer manages that list.
//
// When userID may change the wish on every list it is on and its owner
// manages none of them any more, it is simply handed over. Otherwise its
// owner still keeps it on another list, or it is on a list userID doesn't
// manage: the wish is split, and userID gets a copy of it on wishlist (same
// fields, image, category and dates, so it keeps its place in the list)
// while the original stays on its other lists. A claim moves to the copy
// when none of the people on it can still see the original; the others stay
// on the original, and whoever on them could only see the wish through
// wishlist is released from them as when a wish is taken off a list.
func takeOverWish(userID uuid.UUID, wish models.Wish, wishlist models.Wishlist) (models.Wish, error) {
	wishlists, err := database.GetWishlistsByWishID(wish.ID)
	if err != nil {
		return models.Wish{}, err
	}
	editsAll, _, err := wishEditRights(userID, wishlists)
	if err != nil {
		return models.Wish{}, err
	}
	ownerManagesAny, err := database.UserManagesAnyWishlistOfWish(wish.OwnerID, wish.ID)
	if err != nil {
		return models.Wish{}, err
	}
	if editsAll && !ownerManagesAny {
		if err := database.SetWishOwner(wish.ID, wish.OwnerID, userID); err != nil {
			return models.Wish{}, err
		}
		wish.OwnerID = userID
		return wish, nil
	}

	remaining := []models.Wishlist{}
	for _, other := range wishlists {
		if other.ID != wishlist.ID {
			remaining = append(remaining, other)
		}
	}

	claims, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		return models.Wish{}, err
	}
	// A claim whose people all lose sight of the original moves to the copy,
	// as long as one of them sees the copy's list; otherwise it stays, and
	// they are released below. When only some of them lose sight of it,
	// those who see the copy's list follow it onto a claim of their own,
	// rather than being released from a wish that looks to them just as it
	// did.
	moved := []uuid.UUID{}
	shares := []database.ClaimShare{}
	for _, claim := range claims {
		keptInSight := false
		following := []uuid.UUID{}
		for _, participant := range claim.Participants {
			seen, err := firstWishlistUserCanView(participant.ID, remaining, false)
			if err != nil {
				return models.Wish{}, err
			} else if seen != nil {
				keptInSight = true
				continue
			}
			seesCopy, err := firstWishlistUserCanView(participant.ID, []models.Wishlist{wishlist}, false)
			if err != nil {
				return models.Wish{}, err
			} else if seesCopy != nil {
				following = append(following, participant.ID)
			}
		}
		if len(following) == 0 {
			continue
		} else if !keptInSight {
			moved = append(moved, claim.ID)
		} else {
			shares = append(shares, database.ClaimShare{ClaimID: claim.ID, UserIDs: following})
		}
	}

	// The copy starts from the wish, so a field added to models.Wish later
	// is carried over too. Lists sort their wishes by its dates, which it
	// keeps, so it keeps the wish's place.
	split := wish
	splitID := uuid.New()
	split.GormModel = models.GormModel{ID: splitID, CreatedAt: wish.CreatedAt, UpdatedAt: wish.UpdatedAt}
	split.Enabled = true
	split.OwnerID = userID
	split.ClaimVersion = 0
	split.Owner = models.User{}
	split.Wishlist = models.Wishlist{}

	if err := copyWishImage(wish.ID, split.ID); err != nil {
		return models.Wish{}, err
	}
	split, err = database.SplitWishOffWishlist(wish.ID, wish.OwnerID, wishlist.ID, split, moved, shares)
	if err != nil {
		if cleanupErr := deleteImageFiles(wishImageDir, splitID); cleanupErr != nil {
			logger.Log.Warn("Failed to delete the image copied for a wish that wasn't split. Error: " + cleanupErr.Error())
		}
		return models.Wish{}, err
	}

	// Those left on a claim of either wish that they can't see are released:
	// on the original, whoever only saw it on this list; on the copy,
	// whoever came along with a claim that moved but can't see this list.
	lost := lostClaims{}
	for _, id := range []uuid.UUID{wish.ID, split.ID} {
		off, err := releaseClaimsOfThoseWhoLostSight(id)
		if err != nil {
			logger.Log.Error("Failed to release the claims of those who lost sight of wish '" + id.String() + "'. Error: " + err.Error())
		}
		lost.released = append(lost.released, off.released...)
		lost.asked = append(lost.asked, off.asked...)
	}
	NotifyClaimsReleased(wish, []models.Wishlist{wishlist}, remaining, lost)
	return split, nil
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
func respondWishPlacementOptions(context *gin.Context, status int, message string, userID uuid.UUID, wish models.Wish, wishlists []models.Wishlist) {
	options, hidden, err := wishPlacementOptions(userID, wish.OwnerID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists for the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists for the wish."})
		context.Abort()
		return
	}

	context.JSON(status, gin.H{"message": message, "wish_id": wish.ID, "wish_deleted": false, "wishlists": options, "hidden_wishlists": hidden})
}

// wishPlacementOptions lists the wishlists a wish is on, or could be put
// on, for the user's picker: every list the wish's owner owns or
// collaborates on that the user may change, and the lists the wish is on
// that the user can see. The wish's lists the user can't see are only
// counted, in hidden.
func wishPlacementOptions(userID uuid.UUID, wishOwnerID uuid.UUID, wishlists []models.Wishlist) (options []models.WishPlacementObject, hidden int, err error) {
	options = []models.WishPlacementObject{}

	placed := map[uuid.UUID]bool{}
	for _, wishlist := range wishlists {
		placed[wishlist.ID] = true
	}

	owned, err := database.GetOwnedWishlists(wishOwnerID)
	if err != nil {
		return nil, 0, err
	}
	shared, err := database.GetWishlistsByUserIDThroughWishlistCollaborations(wishOwnerID)
	if err != nil {
		return nil, 0, err
	}
	// The wish's own lists come last, for one its owner no longer manages.
	candidates := []models.Wishlist{}
	seen := map[uuid.UUID]bool{}
	for _, wishlist := range append(append(owned, shared...), wishlists...) {
		if !seen[wishlist.ID] {
			seen[wishlist.ID] = true
			candidates = append(candidates, wishlist)
		}
	}

	ownerNames := map[uuid.UUID]string{}
	for _, wishlist := range candidates {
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

		if !visible {
			if placed[wishlist.ID] {
				hidden++
			}
			continue
		}

		ownerName, known := ownerNames[wishlist.OwnerID]
		if !known {
			owner, err := database.GetUserProfile(wishlist.OwnerID)
			if err != nil {
				return nil, 0, err
			}
			ownerName = strings.TrimSpace(owner.FirstName + " " + owner.LastName)
			ownerNames[wishlist.OwnerID] = ownerName
		}
		options = append(options, models.WishPlacementObject{
			ID:        wishlist.ID,
			Name:      wishlist.Name,
			Placed:    placed[wishlist.ID],
			CanEdit:   canEdit,
			Expired:   wishlistExpired(wishlist),
			OwnerID:   wishlist.OwnerID,
			OwnerName: ownerName,
		})
	}

	return options, hidden, nil
}

// wishlistExpired reports whether a wishlist that expires is past its date.
func wishlistExpired(wishlist models.Wishlist) bool {
	return wishlist.Expires != nil && *wishlist.Expires && wishlist.Date != nil && wishlist.Date.Before(time.Now())
}

// wishOccasion is where a wish on these wishlists stands against their dates:
// one of the models.WishOccasion values.
func wishOccasion(wishlists []models.Wishlist) string {
	occasion := models.WishOccasionNone
	for _, wishlist := range wishlists {
		if wishlistExpired(wishlist) {
			occasion = models.WishOccasionPast
		} else if wishlist.Expires != nil && *wishlist.Expires && wishlist.Date != nil {
			return models.WishOccasionComing
		}
	}
	return occasion
}

// describeWishPlacements is what a wish shows someone who may change it on
// the list it is shown on: the wish's wishlists they can see, how many it
// is on in all, whether they may change it on every one of them, and then its
// occasion.
func describeWishPlacements(wishID uuid.UUID, userID uuid.UUID) (visible []models.WishlistMinimal, count int, editsAll bool, occasion string, err error) {
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		return nil, 0, false, "", err
	}

	visible = []models.WishlistMinimal{}
	editsAll = len(wishlists) > 0
	for _, wishlist := range wishlists {
		canEdit, err := userCanEditWishlist(userID, wishlist.ID)
		if err != nil {
			return nil, 0, false, "", err
		}
		canView := canEdit
		if !canView {
			editsAll = false
			canView, err = userCanViewWishlist(userID, wishlist.ID)
			if err != nil {
				return nil, 0, false, "", err
			}
		}
		if canView {
			visible = append(visible, models.WishlistMinimal{ID: wishlist.ID, Name: wishlist.Name})
		}
	}

	// Someone who can't change every list may not even see them all, and
	// mustn't learn anything about the others.
	if editsAll {
		occasion = wishOccasion(wishlists)
	}
	return visible, len(wishlists), editsAll, occasion, nil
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

// NotifyWishDeleted ends the claims of a wish that was deleted from the
// wishlists in from, keeping the gifts already given or bought in their
// buyers' history (see releaseClaimsOfThoseWhoLostSight), and e-mails, in the
// background and only when e-mail is set up, those who hadn't given it. Every
// way of deleting a wish (the web app and the MCP server's delete_wish) calls
// it, so claimers are always told.
func NotifyWishDeleted(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist) {
	lost, err := releaseClaimsOfThoseWhoLostSight(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to end the claims of deleted wish '" + wish.ID.String() + "'. Error: " + err.Error())
	}
	if config.ConfigFile.SMTPEnabled {
		go deletedWishNotifier(wish, from, remaining, lost)
	}
}

// deletedWishNotifier is called once a wish is deleted; tests replace it.
var deletedWishNotifier = notifyDeletedWishClaimers

// notifyDeletedWishClaimers e-mails those who were on a claim of a deleted
// wish. Each is told about a claimable list in from that they can see, so the
// e-mail never names a list they can't, and nobody who still sees the wish
// elsewhere is told.
func notifyDeletedWishClaimers(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
	for _, claimerID := range lost.released {
		notifyDeletedWishClaimer(claimerID, models.WishObject{Name: wish.Name}, from, remaining, sendDeletedWish)
	}
	notifyAskedWishClaimers(wish, from, remaining, lost)
}

// notifyAskedWishClaimers e-mails those who had bought a wish they can no
// longer see that "My claims" asks whether they gave it.
func notifyAskedWishClaimers(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
	for _, claimerID := range lost.asked {
		notifyDeletedWishClaimer(claimerID, models.WishObject{Name: wish.Name}, from, remaining, utilities.SendSMTPBoughtWishRemoved)
	}
}

// sendDeletedWish and sendReleasedWish are the two texts of the e-mail about
// a wish that is gone, for someone who hadn't bought it yet.
func sendDeletedWish(claimer models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	return utilities.SendSMTPDeletedClaimedWish(claimer, wish, wishlist, false)
}

func sendReleasedWish(claimer models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	return utilities.SendSMTPDeletedClaimedWish(claimer, wish, wishlist, true)
}

// notifyDeletedWishClaimer e-mails one person on a claim of a deleted wish,
// unless they still see it on a list in remaining. released says their claim
// was released.
func notifyDeletedWishClaimer(claimerID uuid.UUID, wishObject models.WishObject, from []models.Wishlist, remaining []models.Wishlist, send func(models.User, models.WishObject, models.WishlistUser) error) {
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
	if err := send(claimer, wishObject, wishlistObject); err != nil {
		logger.Log.Error("Failed to e-mail the claimer of a deleted wish. Error: " + err.Error())
	}
}

// NotifyClaimsReleased e-mails, in the background and only when e-mail is
// set up, the people releaseClaimsOfThoseWhoLostSight took off their claims
// of a wish when it left the wishlists in from, as the deleted-wish e-mail
// does, adding that their claim was released, or that they are asked whether
// they gave a gift they had bought. Anyone who still sees the wish on a list
// in remaining isn't told.
func NotifyClaimsReleased(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
	if config.ConfigFile.SMTPEnabled && len(lost.released)+len(lost.asked) > 0 {
		go claimsReleasedNotifier(wish, from, remaining, lost)
	}
}

// claimsReleasedNotifier is called once claims of a wish are released; tests
// replace it.
var claimsReleasedNotifier = notifyReleasedWishClaimers

func notifyReleasedWishClaimers(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
	for _, claimerID := range lost.released {
		notifyDeletedWishClaimer(claimerID, models.WishObject{Name: wish.Name}, from, remaining, sendReleasedWish)
	}
	notifyAskedWishClaimers(wish, from, remaining, lost)
}

// lostClaims are the people no longer on a claim of a wish they can't see any
// more, for telling them: released had their claim end, and asked had bought
// the gift, so "My claims" asks whether they gave it. Those who had given it
// are in neither, as nothing changes for them.
type lostClaims struct {
	released []uuid.UUID
	asked    []uuid.UUID
}

// releaseClaimsOfThoseWhoLostSight takes everyone off their live claim of a
// wish who can no longer see any of its wishlists, or who has come to own or
// collaborate on one of them (#205). Either way the claim would go on holding
// units on the lists the wish is still on while its claimer can't release
// it, having no list to see it through, or isn't shown it, managing the wish.
// A deleted wish has no wishlists, so everyone on its claims is.
//
// A claim nobody on it can see any more is archived instead when they had
// bought or given the gift, which keeps it on their "My claims" page.
func releaseClaimsOfThoseWhoLostSight(wishID uuid.UUID) (lostClaims, error) {
	released := lostClaims{}
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		return released, err
	} else if len(claims) == 0 {
		return released, nil
	}
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		return released, err
	}

	for _, claim := range claims {
		lost := []uuid.UUID{}
		for _, participant := range claim.Participants {
			manages, err := database.UserManagesAnyWishlistOfWish(participant.ID, wishID)
			if err != nil {
				return released, err
			}
			if !manages {
				seen, err := firstWishlistUserCanView(participant.ID, wishlists, false)
				if err != nil {
					return released, err
				} else if seen != nil {
					continue
				}
			}
			lost = append(lost, participant.ID)
		}
		if len(lost) == 0 {
			continue
		}

		plan, err := database.GetWishClaimPlan(claim.ID)
		if errors.Is(err, database.ErrJoinedClaimNotFound) {
			continue
		} else if err != nil {
			return released, err
		}
		archived, err := database.ArchiveClaimOfRemovedWish(wishID, claim.ID, lost)
		if err != nil {
			return released, err
		}
		if !archived {
			for _, userID := range lost {
				if err := database.LeaveWishClaim(wishID, userID); errors.Is(err, database.ErrWishClaimNotFound) {
					continue
				} else if err != nil {
					return released, err
				}
				released.released = append(released.released, userID)
			}
		} else if plan.Progress != models.WishClaimGiven {
			released.asked = append(released.asked, lost...)
		}
	}
	return released, nil
}

// releaseLostClaims runs releaseClaimsOfThoseWhoLostSight for each wish
// after a change that may have taken it out of its claimers' sight. The
// change has been made, so a failure is only logged; the claims are released
// the next time the wish's lists change.
func releaseLostClaims(wishIDs ...uuid.UUID) {
	for _, wishID := range wishIDs {
		if _, err := releaseClaimsOfThoseWhoLostSight(wishID); err != nil {
			logger.Log.Error("Failed to release the claims of those who lost sight of wish '" + wishID.String() + "'. Error: " + err.Error())
		}
	}
}

// releaseLostClaimsOnWishlists runs releaseLostClaims for the claimed wishes
// on the wishlists, after their sharing or collaborators changed. Nobody is
// e-mailed: these changes never have been.
func releaseLostClaimsOnWishlists(wishlistIDs ...uuid.UUID) {
	wishIDs, err := database.GetClaimedWishIDsOnWishlists(wishlistIDs)
	if err != nil {
		logger.Log.Error("Failed to get the claimed wishes on changed wishlists. Error: " + err.Error())
		return
	}
	releaseLostClaims(wishIDs...)
}

// wishlistIDsOfGroup returns the IDs of the wishlists shared with a group,
// for releaseLostClaimsOnWishlists once the group changes. A failure is
// logged and gives none.
func wishlistIDsOfGroup(groupID uuid.UUID) []uuid.UUID {
	wishlists, err := database.GetWishlistsFromGroup(groupID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of group '" + groupID.String() + "'. Error: " + err.Error())
		return nil
	}
	wishlistIDs := make([]uuid.UUID, 0, len(wishlists))
	for _, wishlist := range wishlists {
		wishlistIDs = append(wishlistIDs, wishlist.ID)
	}
	return wishlistIDs
}

// NotifyWishQuantityLowered e-mails, in the background and only when e-mail
// is set up, everyone on a live claim of a wish whose owner now wants fewer
// than are claimed, so they can decide who still buys theirs. Whoever
// lowered it gets the same answer whether or not anyone is told. Every way
// of changing a wish's quantity (the web app and the MCP server's
// update_wish) calls it.
func NotifyWishQuantityLowered(wish models.Wish) {
	if config.ConfigFile.SMTPEnabled {
		go quantityLoweredNotifier(wish)
	}
}

// quantityLoweredNotifier is called once a wish's quantity is lowered; tests
// replace it.
var quantityLoweredNotifier = notifyOverclaimedWishClaimers

// notifyOverclaimedWishClaimers e-mails everyone on a live claim of a wish
// that now has more units claimed than wanted, naming a claimable list of
// the wish's that they can see.
func notifyOverclaimedWishClaimers(wish models.Wish) {
	claims, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to get the claims of a wish with a lowered quantity. Error: " + err.Error())
		return
	}
	claimed := 0
	for _, claim := range claims {
		claimed += claim.Quantity
	}
	if claimed <= wish.Quantity {
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of a wish with a lowered quantity. Error: " + err.Error())
		return
	}

	wishObject := models.WishObject{Name: wish.Name, Quantity: wish.Quantity, ClaimedQuantity: claimed}
	for _, claim := range claims {
		for _, participant := range claim.Participants {
			wishlist, err := firstWishlistUserCanView(participant.ID, wishlists, true)
			if err != nil {
				logger.Log.Error("Failed to check what the claimer of an over-claimed wish can see. Error: " + err.Error())
				continue
			} else if wishlist == nil {
				continue
			}

			claimer, err := database.GetAllUserInformation(participant.ID)
			if err != nil {
				logger.Log.Error("Failed to get the claimer of an over-claimed wish. Error: " + err.Error())
				continue
			}
			wishlistObject := models.WishlistUser{GormModel: models.GormModel{ID: wishlist.ID}, Name: wishlist.Name}
			if err := utilities.SendSMTPOverclaimedWish(claimer, wishObject, wishlistObject); err != nil {
				logger.Log.Error("Failed to e-mail the claimer of an over-claimed wish. Error: " + err.Error())
			}
		}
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
// wish is on. It covers the body's "quantity" units, or one. With a
// wishlist_id, the answer lists that list's wishes.
func RegisterWishClaim(context *gin.Context) {
	userID, wishID, wishClaimRequest, wishlistObject, ok := checkClaimRequest(context)
	if !ok || !validClaimPlan(context, wishClaimRequest.Note, wishClaimRequest.Contribution) {
		return
	}

	var wishClaim models.WishClaim
	wishClaim.UserID = userID
	wishClaim.WishID = wishID
	wishClaim.Quantity = max(wishClaimRequest.Quantity, 1)
	wishClaim.WishlistID = &wishlistObject.ID
	wishClaim.OpenToJoin = wishClaimRequest.OpenToJoin != nil && *wishClaimRequest.OpenToJoin
	if wishClaimRequest.Note != nil {
		wishClaim.Note = *wishClaimRequest.Note
	}
	wishClaim.ID = uuid.New()

	// Whether enough units are free is only known under the claim's lock, so
	// the claim is simply attempted.
	_, err := database.CreateWishClaimInDB(wishClaim, wishClaimRequest.Contribution)
	if errors.Is(err, database.ErrAlreadyOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You have already claimed this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishAlreadyClaimed) {
		context.JSON(http.StatusBadRequest, gin.H{"error": unitsUnavailableMessage(context, err)})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrClaimedWishNotFound) {
		// Deleted, or marked as received, just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to create claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create claim."})
		context.Abort()
		return
	}

	respondToClaimChange(context, http.StatusCreated, i18n.N("Wish claimed."), wishClaimRequest, wishlistObject.ID, userID)
}

// UpdateWishClaim changes the caller's claim of a wish, through one of the
// wish's wishlists as RegisterWishClaim picks it: how many units it covers
// when the body has "quantity", and whether others may join it when it has
// "open_to_join". Fields left out stay as they are.
func UpdateWishClaim(context *gin.Context) {
	userID, wishID, wishClaimRequest, wishlistObject, ok := checkClaimRequest(context)
	if !ok {
		return
	}

	// checkClaimRequest has refused any quantity but 0 (left out) or a valid
	// one.
	var quantity *int
	if wishClaimRequest.Quantity != 0 {
		quantity = &wishClaimRequest.Quantity
	}
	if quantity == nil && wishClaimRequest.OpenToJoin == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Nothing to change on the claim."})
		context.Abort()
		return
	}

	err := database.UpdateWishClaim(wishID, userID, quantity, wishClaimRequest.OpenToJoin)
	if errors.Is(err, database.ErrWishClaimNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrNotWishClaimOrganizer) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Only the person who organizes this claim can change it."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishAlreadyClaimed) {
		context.JSON(http.StatusBadRequest, gin.H{"error": unitsUnavailableMessage(context, err)})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to update claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update claim."})
		context.Abort()
		return
	}

	respondToClaimChange(context, http.StatusOK, i18n.N("Claim updated."), wishClaimRequest, wishlistObject.ID, userID)
}

// JoinWishClaim puts the caller on the open claim named by the body's
// "claim_id" (POST /wishes/:id/claim/join), through one of the wish's
// wishlists as RegisterWishClaim picks it. claim_id is required: a wish that
// wants several units can have several claims open at once, so the server
// never picks one. The caller must be able to claim the wish themselves, so
// every check RegisterWishClaim makes applies. Joining doesn't change how
// many units the claim covers, so it works on a wish with none left. The
// claim's organizer is e-mailed.
func JoinWishClaim(context *gin.Context) {
	userID, wishID, wishClaimRequest, wishlistObject, ok := checkClaimRequest(context)
	if !ok {
		return
	} else if wishClaimRequest.ClaimID == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Choose the claim to join."})
		context.Abort()
		return
	} else if !validClaimPlan(context, nil, wishClaimRequest.Contribution) {
		return
	}

	err := database.JoinWishClaim(wishID, *wishClaimRequest.ClaimID, userID, wishClaimRequest.Contribution)
	if errors.Is(err, database.ErrAlreadyOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are already on a claim of this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrJoinedClaimNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find that claim on this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishClaimNotOpen) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "That claim isn't open to others."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to join claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to join claim."})
		context.Abort()
		return
	}

	NotifyWishClaimJoined(wishID, *wishClaimRequest.ClaimID, userID)
	respondToClaimChange(context, http.StatusCreated, i18n.N("You joined the claim."), wishClaimRequest, wishlistObject.ID, userID)
}

// NotifyWishClaimJoined e-mails, in the background and only when e-mail is
// set up, the organizer of a claim someone just joined.
func NotifyWishClaimJoined(wishID uuid.UUID, claimID uuid.UUID, joinerID uuid.UUID) {
	if config.ConfigFile.SMTPEnabled {
		go claimJoinedNotifier(wishID, claimID, joinerID)
	}
}

// claimJoinedNotifier is called once someone joins a claim; tests replace it.
var claimJoinedNotifier = notifyClaimOrganizerOfJoin

// sendJoinedClaimMail sends the e-mail notifyClaimOrganizerOfJoin writes;
// tests replace it to see whom it names.
var sendJoinedClaimMail = utilities.SendSMTPJoinedClaim

// notifyClaimOrganizerOfJoin e-mails the organizer of a claim that someone
// joined it, naming a claimable list of the wish's that the organizer can
// see. The joiner is named only when they can see that list too, as
// ConvertWishToWishObject would show them there to a fellow buyer; otherwise
// the e-mail says someone joined.
func notifyClaimOrganizerOfJoin(wishID uuid.UUID, claimID uuid.UUID, joinerID uuid.UUID) {
	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get a wish whose claim was joined. Error: " + err.Error())
		return
	} else if wish == nil {
		return
	}

	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claims of a wish whose claim was joined. Error: " + err.Error())
		return
	}
	var joined *models.WishClaimObject
	for i := range claims {
		if claims[i].ID == claimID {
			joined = &claims[i]
		}
	}
	// The claim may have ended, or the joiner have taken it over, since.
	if joined == nil || joined.User.ID == joinerID {
		return
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of a wish whose claim was joined. Error: " + err.Error())
		return
	}
	wishlist, err := firstWishlistUserCanView(joined.User.ID, wishlists, true)
	if err != nil {
		logger.Log.Error("Failed to check what the organizer of a joined claim can see. Error: " + err.Error())
		return
	} else if wishlist == nil {
		return
	}

	joinerName := ""
	joinerCanView, err := userCanViewWishlist(joinerID, wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to check what the joiner of a claim can see. Error: " + err.Error())
		return
	} else if joinerCanView {
		for _, participant := range joined.Participants {
			if participant.ID == joinerID {
				joinerName = strings.TrimSpace(participant.FirstName + " " + participant.LastName)
			}
		}
	}

	organizer, err := database.GetAllUserInformation(joined.User.ID)
	if err != nil {
		logger.Log.Error("Failed to get the organizer of a joined claim. Error: " + err.Error())
		return
	}
	wishObject := models.WishObject{Name: wish.Name}
	wishlistObject := models.WishlistUser{GormModel: models.GormModel{ID: wishlist.ID}, Name: wishlist.Name}
	if err := sendJoinedClaimMail(organizer, wishObject, wishlistObject, joinerName); err != nil {
		logger.Log.Error("Failed to e-mail the organizer of a joined claim. Error: " + err.Error())
	}
}

// unitsUnavailableMessage tells a claimer how many units of a wish they could
// have instead. Only claimers get it: the owner is refused before any claim
// is looked at.
func unitsUnavailableMessage(context *gin.Context, err error) string {
	var unavailable *database.UnitsUnavailableError
	if errors.As(err, &unavailable) && unavailable.Available > 0 {
		// The count is filled in here, so the message is translated here
		// too: the frontend can't look it up.
		return i18n.TPlural(RequestLanguage(context), unavailable.Available, "Only {count} of this wish can still be claimed.", "Only {count} of this wish can still be claimed.")
	}
	return i18n.N("Wish is already claimed.")
}

// respondToClaimChange answers a claim or a change to one, listing the
// wishlist's wishes when the request named the wishlist.
func respondToClaimChange(context *gin.Context, status int, message string, request models.WishClaimCreationRequest, wishlistID uuid.UUID, userID uuid.UUID) {
	if request.WishlistID == nil {
		context.JSON(status, gin.H{"message": message})
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistID, userID)
	if !ok {
		return
	}
	context.JSON(status, gin.H{"message": message, "wishes": wishObjects})
}

// checkClaimRequest reads a request to claim a wish or change a claim, and
// checks that the caller may claim it through the wishlist the request goes
// through. It has answered the request when ok is false.
func checkClaimRequest(context *gin.Context) (userID uuid.UUID, wishID uuid.UUID, wishClaimRequest models.WishClaimCreationRequest, wishlistObject models.Wishlist, ok bool) {
	var request models.WishClaimCreationRequest
	if !bindJSON(context, &request) {
		return
	}
	wishClaimRequest = request
	if (wishClaimRequest.WishlistID != nil && utilities.HasNilID(*wishClaimRequest.WishlistID)) ||
		(wishClaimRequest.ClaimID != nil && utilities.HasNilID(*wishClaimRequest.ClaimID)) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}
	// Zero means the field was left out, which RegisterWishClaim takes as one.
	if wishClaimRequest.Quantity != 0 && !ValidWishQuantity(wishClaimRequest.Quantity) {
		context.JSON(http.StatusBadRequest, gin.H{"error": wishQuantityError(context)})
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

	wishID, err = utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	wishlists, wishlistObject, found := wishlistForClaim(context, userID, wishID, wishClaimRequest.WishlistID)
	if !found {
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

	// Whoever owns or collaborates on any of the wish's lists helps manage it
	// and is kept from seeing its claims, so they can't claim it through
	// another list. Who added the wish doesn't matter: whoever added it is on
	// one of its lists, unless they have since been removed from it, and then
	// they may claim it like any other member.
	for _, wishlist := range wishlists {
		if wishlist.OwnerID == userID {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot claim wishes on your own wishlist."})
			context.Abort()
			return
		}
	}
	// The owners are refused above with their own answer, so whoever still
	// manages one of the wish's lists collaborates on it. This is the same
	// rule ConvertWishToWishObject hides the claims by.
	manages, err := database.UserManagesAnyWishlistOfWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	} else if manages {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You cannot claim wishes on wishlists where you are a collaborator."})
		context.Abort()
		return
	}

	return userID, wishID, wishClaimRequest, wishlistObject, true
}

// MaxWishQuantity caps how many of a wish its owner may ask for.
const MaxWishQuantity = 99

// wishQuantityError refuses a quantity outside 1 to MaxWishQuantity, in the
// language of the request: the limit is filled in here, so the frontend
// can't look the message up.
func wishQuantityError(context *gin.Context) string {
	return i18n.T(RequestLanguage(context), "The quantity must be a whole number from 1 to {max}.", "max", strconv.Itoa(MaxWishQuantity))
}

// ValidWishQuantity reports whether a wish may ask for quantity units, or a
// claim cover that many.
func ValidWishQuantity(quantity int) bool {
	return quantity >= 1 && quantity <= MaxWishQuantity
}

// RemoveWishClaim takes the caller off the claim of a wish they're on
// (POST /wishes/:id/claim/leave, or /unclaim). Being on the claim is all it
// takes, so someone who can no longer see any of the wish's lists, or who has
// since come to manage one, can still leave; the answer tells them nothing
// beyond whether they were on a claim. A "wishlist_id" in the body only asks
// for that list's wishes back, and must be a list of the wish's the caller
// can see.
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

	// The list is checked before leaving, so a request naming a bad one
	// changes nothing.
	if wishClaimRequest.WishlistID != nil {
		wishlists, err := database.GetWishlistsByWishID(wishID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
			context.Abort()
			return
		}
		canView := false
		if wishlist, found := findWishlist(wishlists, *wishClaimRequest.WishlistID); found {
			canView, err = userCanViewWishlist(userID, wishlist.ID)
			if err != nil {
				logger.Log.Error("Failed to verify access to wishlist. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access to wishlist."})
				context.Abort()
				return
			}
		}
		if !canView {
			context.JSON(http.StatusNotFound, gin.H{"error": "Failed to find wishlist."})
			context.Abort()
			return
		}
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

	wishObjects, ok := wishesOnWishlistForResponse(context, *wishClaimRequest.WishlistID, userID)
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

	changesQuantity := wish.Quantity != nil && *wish.Quantity != wishOriginal.Quantity
	changesSharedFields := wish.Name != wishOriginal.Name || wish.URL != wishOriginal.URL || wish.Note != wishOriginal.Note ||
		!samePrice(wish.Price, wishOriginal.Price) || wish.Image != "" || wish.ImageDelete || changesQuantity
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

	// A quantity below what is already claimed is accepted like any other:
	// refusing it would tell the owner about the claims. The claimers are
	// told instead, once the change is saved.
	previousQuantity := wishOriginal.Quantity
	if changesQuantity {
		if !ValidWishQuantity(*wish.Quantity) {
			context.JSON(http.StatusBadRequest, gin.H{"error": wishQuantityError(context)})
			context.Abort()
			return
		}
		wishOriginal.Quantity = *wish.Quantity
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

	if changesQuantity {
		*wishOriginal, err = database.UpdateWishAndQuantityInDB(*wishOriginal)
	} else {
		*wishOriginal, err = database.UpdateWishInDB(*wishOriginal)
	}
	if err != nil {
		logger.Log.Error("Failed to update wish in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update wish in database."})
		context.Abort()
		return
	}

	if changesQuantity && wishOriginal.Quantity < previousQuantity {
		NotifyWishQuantityLowered(*wishOriginal)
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
