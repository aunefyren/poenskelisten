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
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func RegisterWishlist(context *gin.Context) {
	// Create wishlist request
	var wishlist models.WishlistCreationRequest
	var wishlistdb models.Wishlist
	var now = time.Now()

	if !bindJSON(context, &wishlist) {
		return
	}
	if wishlist.Groups != nil && utilities.HasNilID(*wishlist.Groups...) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	groupContextID, err := optionalQueryID(context, "groupContextID")
	if err != nil {
		logger.Log.Error("Failed to parse group context ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group context ID."})
		context.Abort()
		return
	}

	// Trim request input

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	if wishlist.Groups != nil {
		for _, groupID := range *wishlist.Groups {
			MembershipStatus, err := database.VerifyUserMembershipToGroup(userID, groupID)
			if err != nil {
				logger.Log.Error("Failed to verify membership to group. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
				context.Abort()
				return
			} else if !MembershipStatus {
				context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of one/more groups."})
				context.Abort()
				return
			}
		}
	}

	// The answer lists the group's wishlists, which only its members may see.
	if groupContextID != nil && !requireGroupMembership(context, userID, *groupContextID) {
		return
	}

	// Any name will do, however short; bindJSON has trimmed it, so one of
	// only spaces is empty here.
	if wishlist.Name == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wishlist needs a name.", "field": "name"})
		context.Abort()
		return
	}

	wishlistdb.Expires = &wishlist.Expires

	if wishlist.Date != nil && wishlistdb.Expires != nil && *wishlistdb.Expires {
		newDate, err := time.Parse("2006-01-02T15:04:05.000Z", *wishlist.Date)
		if err != nil {
			logger.Log.Error("Failed to parse date time. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse date time."})
			context.Abort()
			return
		}
		wishlistdb.Date = &newDate

		if now.After(*wishlistdb.Date) && *wishlistdb.Expires {
			context.JSON(http.StatusBadRequest, gin.H{"error": "The date of the wishlist must be in the future."})
			context.Abort()
			return
		}
	} else {
		wishlistdb.Date = &now
	}

	unique_wish_name, err := database.VerifyUniqueWishlistNameForUser(wishlist.Name, userID)
	if err != nil {
		logger.Log.Error("Failed to verify unique wishlist name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique wishlist name."})
		context.Abort()
		return
	} else if !unique_wish_name {
		context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wishlist with that name on your profile.", "field": "name"})
		context.Abort()
		return
	}

	// Finalize wishlist object
	wishlistdb.OwnerID = userID
	wishlistdb.Description = wishlist.Description
	wishlistdb.Name = wishlist.Name
	wishlistdb.Claimable = &wishlist.Claimable
	wishlistdb.HideClaimers = &wishlist.HideClaimers
	wishlistdb.ID = uuid.New()
	wishlistdb.Public = &wishlist.Public
	wishlistdb.PublicHash = uuid.New()

	if *wishlistdb.Public && *wishlistdb.Claimable {
		context.JSON(http.StatusBadRequest, gin.H{"error": "A wishlist cannot have claimable wishes and be public to users without accounts."})
		context.Abort()
		return
	}

	// Create wishlist in DB
	wishlistdb, err = database.CreateWishlistInDB(wishlistdb)
	if err != nil {
		logger.Log.Error("Failed to create wishlist in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create wishlist in database."})
		context.Abort()
		return
	}

	var wishlists_with_users []models.WishlistUser

	// If a group was referenced, create the wishlist membership
	if wishlist.Groups != nil {
		for _, groupID := range *wishlist.Groups {
			var wishlistMembershipDB models.WishlistMembership
			wishlistMembershipDB.GroupID = groupID
			wishlistMembershipDB.WishlistID = wishlistdb.ID
			wishlistMembershipDB.ID = uuid.New()

			// Add group membership to database
			_, err := database.CreateWishlistMembershipInDB(wishlistMembershipDB)
			if err != nil {
				logger.Log.Error("Failed to create membership to wishlist. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create membership to wishlist."})
				context.Abort()
				return
			}
		}
	}

	if groupContextID != nil {
		wishlists_with_users, err = GetWishlistObjectsFromGroup(*groupContextID, userID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist objects from group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist objects from group."})
			context.Abort()
			return
		}
	} else {
		wishlists_with_users, err = GetWishlistObjects(userID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist objects. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist objects."})
			context.Abort()
			return
		}
	}

	// Sort wishlists by creation date
	sort.Slice(wishlists_with_users, func(i, j int) bool {
		return wishlists_with_users[j].CreatedAt.Before(wishlists_with_users[i].CreatedAt)
	})

	context.JSON(http.StatusCreated, gin.H{"message": "Wishlist created.", "wishlists": wishlists_with_users})
}

func DeleteWishlist(context *gin.Context) {
	var wishlistObjects = []models.WishlistUser{}
	var wishlist = context.Param("wishlist_id")

	// Get user ID
	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	// Parse wishlist id
	wishlist_id_int, err := utilities.ParseID(wishlist)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	groupID, err := optionalQueryID(context, "group")
	if err != nil {
		logger.Log.Error("Failed to parse group ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group ID."})
		context.Abort()
		return
	}

	// Verify wishlist owner
	MembershipStatus, err := database.VerifyUserOwnershipToWishlist(UserID, wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	} else if !MembershipStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not the owner of this wishlist."})
		context.Abort()
		return
	}

	// The answer lists the group's wishlists: refuse a group the caller isn't
	// in before the list is deleted, not after.
	if groupID != nil && !requireGroupMembership(context, UserID, *groupID) {
		return
	}

	err = database.DeleteWishlist(wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to delete wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete wishlist."})
		context.Abort()
		return
	}
	releaseLostClaimsOnWishlists(wishlist_id_int)

	deleteWishlistImages(wishlist_id_int)

	if groupID == nil {
		wishlistObjects, err = GetWishlistObjects(UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist objects for user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist objects for user."})
			context.Abort()
			return
		}
	} else {
		wishlistObjects, err = GetWishlistObjectsFromGroup(*groupID, UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlists for group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlists for group."})
			context.Abort()
			return
		}
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusOK, gin.H{"wishlists": wishlistObjects, "message": "Wishlist deleted."})

}

func GetWishlistObjectsFromGroup(group_id uuid.UUID, RequestUserID uuid.UUID) (wishlistObjects []models.WishlistUser, err error) {
	wishlists, err := database.GetWishlistsFromGroup(group_id)
	if err != nil {
		return []models.WishlistUser{}, err
	}

	wishlistObjects, err = ConvertWishlistsToWishlistObjects(wishlists, &RequestUserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlists to objects. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to convert wishlists to objects.")
	}

	return wishlistObjects, nil
}

func GetWishlist(context *gin.Context) {

	// Create wishlist request
	var wishlist_id = context.Param("wishlist_id")

	// Get user ID
	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	// parse wishlist id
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

	wishlist_with_user, err := GetWishlistObject(wishlist_id_int, UserID)
	if errors.Is(err, database.ErrWishlistNotFound) || errors.Is(err, database.ErrUserNotFound) {
		// The wishlist, or the owner whose profile it's rendered with, is gone
		// or disabled.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get wishlist object."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to get wishlist object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"wishlist": wishlist_with_user, "message": "Wishlist retrieved.", "public_url": config.ConfigFile.PoenskelistenExternalURL})

}

func GetWishlistObject(WishlistID uuid.UUID, RequestUserID uuid.UUID) (wishlistObject models.WishlistUser, err error) {
	wishlist, err := database.GetWishlist(WishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist '" + WishlistID.String() + "' from DB. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	wishlistObject, err = ConvertWishlistToWishlistObject(wishlist, &RequestUserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlist '" + WishlistID.String() + "' to object. Returning. Error: " + err.Error())
		return models.WishlistUser{}, fmt.Errorf("Failed to convert wishlist '%s' to object: %w", WishlistID, err)
	}

	return
}

func GetWishlists(context *gin.Context) {
	var group_id string
	var wishlistObjects = []models.WishlistUser{}

	// Get user ID
	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	group_id, okay := context.GetQuery("group")
	if !okay {
		wishlistObjects, err = GetAllWishlistObjects(UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist objects for user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist objects for user."})
			context.Abort()
			return
		}

	} else {
		// Parse group id
		group_id_int, err := utilities.ParseID(group_id)
		if err != nil {
			logger.Log.Error("Failed to parse group ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group ID."})
			context.Abort()
			return
		}

		// Verify membership to group exists
		MembershipStatus, err := database.VerifyUserMembershipToGroup(UserID, group_id_int)
		if err != nil {
			logger.Log.Error("Failed to verify membership to group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
			context.Abort()
			return
		} else if !MembershipStatus {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of this group."})
			context.Abort()
			return
		}

		wishlistObjects, err = GetWishlistObjectsFromGroup(group_id_int, UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlists for group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlists for group."})
			context.Abort()
			return
		}
	}

	logger.Log.Debug("Wishlists found: " + strconv.Itoa(len(wishlistObjects)))

	ownedString, ownedOkay := context.GetQuery("owned")
	if ownedOkay && ownedString == "true" {
		newWishlistList := []models.WishlistUser{}
		for _, wishlistObject := range wishlistObjects {
			if wishlistObject.Owner.ID == UserID {
				newWishlistList = append(newWishlistList, wishlistObject)
			} else {
				for _, collaborator := range wishlistObject.Collaborators {
					if collaborator.User.ID == UserID {
						newWishlistList = append(newWishlistList, wishlistObject)
						break
					}
				}
			}
		}
		wishlistObjects = newWishlistList
	}

	notAMemberOfGroupIDString, notAMemberOfGroupIDOkay := context.GetQuery("notAMemberOfGroupID")
	if notAMemberOfGroupIDOkay {
		notAMemberOfGroupID, err := utilities.ParseID(notAMemberOfGroupIDString)
		if err != nil {
			logger.Log.Error("Failed to parse group ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group ID."})
			context.Abort()
			return
		}

		groupWishlists, err := database.GetWishlistsFromGroup(notAMemberOfGroupID)
		if err != nil {
			logger.Log.Error("Failed to get wishlists from group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlists from group."})
			context.Abort()
			return
		}

		newWishlistList := []models.WishlistUser{}
		for _, wishlistObject := range wishlistObjects {
			found := false
			for _, groupWishlist := range groupWishlists {
				if wishlistObject.ID == groupWishlist.ID {
					found = true
					break
				}
			}
			if !found {
				newWishlistList = append(newWishlistList, wishlistObject)
			}
		}
		wishlistObjects = newWishlistList
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].WishUpdatedAt.Before(wishlistObjects[i].WishUpdatedAt)
	})

	// Respect expired parameter
	expiredString, okay := context.GetQuery("expired")
	if okay && strings.ToLower(expiredString) == "true" {
		newWishlists := []models.WishlistUser{}
		for _, wishlistObject := range wishlistObjects {
			if wishlistObject.Expires != nil && wishlistObject.Date != nil && *wishlistObject.Expires && wishlistObject.Date.Before(time.Now()) {
				newWishlists = append(newWishlists, wishlistObject)
			}
		}
		wishlistObjects = newWishlists
	} else if okay && strings.ToLower(expiredString) == "false" {
		newWishlists := []models.WishlistUser{}
		for _, wishlistObject := range wishlistObjects {
			if wishlistObject.Expires == nil || wishlistObject.Date == nil || !*wishlistObject.Expires || (*wishlistObject.Expires && wishlistObject.Date.After(time.Now())) {
				newWishlists = append(newWishlists, wishlistObject)
			}
		}
		wishlistObjects = newWishlists
	}

	topString, okay := context.GetQuery("top")
	if okay {
		topInt, err := strconv.Atoi(topString)
		if err == nil && topInt > 0 && len(wishlistObjects) > topInt {
			wishlistObjects = wishlistObjects[0:topInt]
		}
	}

	context.JSON(http.StatusOK, gin.H{"wishlists": wishlistObjects, "message": "Wishlists retrieved."})
}

// Return wishlists you either own or are a collaborator of
func GetWishlistObjects(UserID uuid.UUID) (wishlistObjects []models.WishlistUser, err error) {
	wishlistObjects = []models.WishlistUser{}

	wishlists, err := database.GetOwnedWishlists(UserID)
	if err != nil {
		logger.Log.Error("Failed to get owned wishlists for user '" + UserID.String() + "'. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to get owned wishlists for user '" + UserID.String() + "'.")
	}

	wishlistsThroughCollab, err := database.GetWishlistsByUserIDThroughWishlistCollaborations(UserID)
	if err != nil {
		logger.Log.Error("Failed to get collaboration wishlists for user '" + UserID.String() + "'. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to get collaboration wishlists for user '" + UserID.String() + "'.")
	}

	wishlists = append(wishlists, wishlistsThroughCollab...)

	wishlistObjects, err = ConvertWishlistsToWishlistObjects(wishlists, &UserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlists to objects. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to convert wishlists to objects.")
	}

	return wishlistObjects, nil
}

// Return any wishlist you have access to
func GetAllWishlistObjects(UserID uuid.UUID) (wishlistObjects []models.WishlistUser, err error) {
	err = nil
	wishlistObjects = []models.WishlistUser{}
	wishlists := []models.Wishlist{}

	// Wishlists you are an owner of
	wishlists, err = database.GetOwnedWishlists(UserID)
	if err != nil {
		logger.Log.Error("Failed to get owned wishlists for user '" + UserID.String() + "'. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to get owned wishlists for user '" + UserID.String() + "'.")
	}

	logger.Log.Debug("Owned wishlists found: " + strconv.Itoa(len(wishlists)))

	// Wishlists you are a collaborator on
	wishlistsThroughCollaborations, err := database.GetWishlistsByUserIDThroughWishlistCollaborations(UserID)
	if err != nil {
		logger.Log.Error("Failed to get collaboration wishlists for user '" + UserID.String() + "'. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to get collaboration wishlists for user '" + UserID.String() + "'.")
	}

	logger.Log.Debug("Wishlist collaborations found: " + strconv.Itoa(len(wishlistsThroughCollaborations)))

	for _, wishlistThroughCollaboration := range wishlistsThroughCollaborations {
		found := false
		for _, wishlist := range wishlists {
			if wishlist.ID == wishlistThroughCollaboration.ID {
				found = true
				break
			}
		}
		if !found {
			wishlists = append(wishlists, wishlistThroughCollaboration)
		}
	}

	// Wishlists you can see through group memberships
	wishlistsThroughMemberships, err := database.GetWishlistsByUserIDThroughWishlistMemberships(UserID)
	if err != nil {
		logger.Log.Error("Failed to get membership wishlists for user '" + UserID.String() + "'. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to get membership wishlists for user '" + UserID.String() + "'.")
	}

	logger.Log.Debug("Wishlist memberships found: " + strconv.Itoa(len(wishlistsThroughMemberships)))

	for _, wishlistsThroughMembership := range wishlistsThroughMemberships {
		found := false
		for _, wishlist := range wishlists {
			if wishlist.ID == wishlistsThroughMembership.ID {
				found = true
				break
			}
		}
		if !found {
			wishlists = append(wishlists, wishlistsThroughMembership)
		}
	}

	wishlistObjects, err = ConvertWishlistsToWishlistObjects(wishlists, &UserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlists to objects. Returning. Error: " + err.Error())
		return wishlistObjects, errors.New("Failed to convert wishlists to objects.")
	}

	return wishlistObjects, nil
}

func JoinWishlist(context *gin.Context) {
	// Create groupmembership request
	var wishlist_id = context.Param("wishlist_id")
	var wishlistmembership models.WishlistMembershipCreationRequest

	if !bindJSON(context, &wishlistmembership) {
		return
	}
	if utilities.HasNilID(wishlistmembership.Groups...) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	if len(wishlistmembership.Groups) < 1 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You must provide one or more groups."})
		context.Abort()
		return
	}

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

	// Verify wishlist is owned by requester
	wishlistOwned, err := database.VerifyUserOwnershipToWishlist(UserID, wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to verify ownership to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership to wishlist."})
		context.Abort()
		return
	} else if !wishlistOwned {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Only owners can edit their wishlist."})
		context.Abort()
		return
	}

	// Every group is checked before any is shared, so a refusal shares none.
	// A wishlist is only shared with groups its owner is in, as
	// APIAddWishlistsToGroup and the MCP have it.
	groups := []uuid.UUID{}
	for _, groupID := range wishlistmembership.Groups {
		if slices.Contains(groups, groupID) {
			continue
		}

		// A deleted group keeps its memberships, so it is looked up too.
		_, err := database.GetGroupInformation(groupID)
		if err != nil && !errors.Is(err, database.ErrGroupNotFound) {
			logger.Log.Error("Failed to get group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get group."})
			context.Abort()
			return
		}
		isMember, memberErr := database.VerifyUserMembershipToGroup(UserID, groupID)
		if memberErr != nil {
			logger.Log.Error("Failed to verify membership to group. Error: " + memberErr.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
			context.Abort()
			return
		} else if err != nil || !isMember {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You must be a member of the group."})
			context.Abort()
			return
		}

		// Verify membership doesnt exist
		MembershipStatus, err := database.VerifyGroupMembershipToWishlist(wishlist_id_int, groupID)
		if err != nil {
			logger.Log.Error("Failed to verify membership to group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
			context.Abort()
			return
		} else if MembershipStatus {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Wishlist membership already exists."})
			context.Abort()
			return
		}

		groups = append(groups, groupID)
	}

	for _, groupID := range groups {
		wishlistmembershipdb := models.WishlistMembership{GroupID: groupID, WishlistID: wishlist_id_int, Enabled: true}
		wishlistmembershipdb.ID = uuid.New()

		// Add group membership to database
		_, err = database.CreateWishlistMembershipInDB(wishlistmembershipdb)
		if err != nil {
			logger.Log.Error("Failed to create wishlist membership. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create wishlist membership."})
			context.Abort()
			return
		}
	}

	// get new group list
	wishlistObjects, err := GetWishlistObjects(UserID)
	if err != nil {
		logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
		context.Abort()
		return
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusCreated, gin.H{"message": "Wishlist member joined.", "wishlists": wishlistObjects})
}

func RemoveFromWishlist(context *gin.Context) {
	// Create groupmembership request
	var wishlist_id = context.Param("wishlist_id")
	var wishlistObjects = []models.WishlistUser{}

	var wishlistMembershipRequest models.WishlistMembershipDeletionRequest
	if !bindJSON(context, &wishlistMembershipRequest) {
		return
	}
	if utilities.HasNilID(wishlistMembershipRequest.Group) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	// Parse group id
	wishlist_id_int, err := utilities.ParseID(wishlist_id)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	groupID, err := optionalQueryID(context, "group")
	if err != nil {
		logger.Log.Error("Failed to parse group ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group ID."})
		context.Abort()
		return
	}

	// Verify membership exists
	MembershipStatus, err := database.VerifyGroupMembershipToWishlist(wishlist_id_int, wishlistMembershipRequest.Group)
	if err != nil {
		logger.Log.Error("Failed to verify membership to wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to wishlist."})
		context.Abort()
		return
	} else if !MembershipStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Wishlist membership doesn't exist."})
		context.Abort()
		return
	}

	ownWishlist, err := database.VerifyUserOwnershipToWishlist(UserID, wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
		context.Abort()
		return
	} else if !ownWishlist {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Only owners can edit their wishlist memberships."})
		context.Abort()
		return
	}

	// Get the membership id
	membershipFound, wishlistmembership, err := database.GetMembershipIDForGroupToWishlist(wishlist_id_int, wishlistMembershipRequest.Group)
	if err != nil {
		logger.Log.Error("Failed to get group membership ID. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get group membership ID."})
		context.Abort()
		return
	} else if !membershipFound {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find group membership ID."})
		context.Abort()
		return
	}

	// The answer lists the group's wishlists: refuse a group the caller isn't
	// in before the membership is deleted, not after.
	if groupID != nil && !requireGroupMembership(context, UserID, *groupID) {
		return
	}

	// Delete the membership
	err = database.DeleteWishlistMembership(wishlistmembership.ID)
	if err != nil {
		logger.Log.Error("Failed to delete wishlist membership. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete wishlist membership."})
		context.Abort()
		return
	}
	releaseLostClaimsOnWishlists(wishlistmembership.WishlistID)

	if groupID == nil {
		wishlistObjects, err = GetWishlistObjects(UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlist objects for user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist objects for user."})
			context.Abort()
			return
		}
	} else {
		wishlistObjects, err = GetWishlistObjectsFromGroup(*groupID, UserID)
		if err != nil {
			logger.Log.Error("Failed to get wishlists for group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlists for group."})
			context.Abort()
			return
		}
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusCreated, gin.H{"message": "Group member removed.", "wishlists": wishlistObjects})
}

func APIUpdateWishlist(context *gin.Context) {

	// Create wishlist request
	var wishlist_id = context.Param("wishlist_id")
	var wishlist models.WishlistUpdateRequest

	if !bindJSON(context, &wishlist) {
		return
	}

	// Trim request input

	// Parse group id
	wishlist_id_int, err := utilities.ParseID(wishlist_id)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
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

	// Verify if collaboration exists
	collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlist_id_int, UserID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	}

	WishlistOwnership, err := database.VerifyUserOwnershipToWishlist(UserID, wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of group. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of group."})
		context.Abort()
		return
	} else if !WishlistOwnership && !collaborationStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You can only edit wishlists you own or collaborate on."})
		context.Abort()
		return
	}

	// Get original wishlist from DB
	wishlistOriginal, err := database.GetWishlist(wishlist_id_int)
	if err != nil {
		logger.Log.Error("Failed to get wishlist object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist object."})
		context.Abort()
		return
	}

	// Any name will do, however short, but not none; bindJSON has trimmed it.
	if wishlist.Name == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The wishlist needs a name.", "field": "name"})
		context.Abort()
		return
	}

	// Validate if name has changed
	if wishlistOriginal.Name != wishlist.Name {
		// Names are unique per owner, and a collaborator edits on the owner's
		// behalf, so check against the owner's wishlists rather than the caller's.
		unique_wish_name, err := database.VerifyUniqueWishlistNameForUser(wishlist.Name, wishlistOriginal.OwnerID)
		if err != nil {
			logger.Log.Error("Failed to verify unique wishlist name. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique wishlist name."})
			context.Abort()
			return
		} else if !unique_wish_name {
			context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wishlist with that name on your profile.", "field": "name"})
			context.Abort()
			return
		}
	}

	// Parse expiration date
	if wishlist.Date != nil {
		newDate, err := time.Parse("2006-01-02T15:04:05.000Z", *wishlist.Date)
		if err != nil {
			logger.Log.Error("Failed to parse date request. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse date request."})
			context.Abort()
			return
		}
		wishlistOriginal.Date = &newDate
	}

	// A fresh public link is only issued when a private wishlist is made public
	// again, so making it private and re-publishing revokes a leaked link while
	// ordinary edits keep already-shared links working.
	wasPublic := wishlistOriginal.Public != nil && *wishlistOriginal.Public
	if wishlist.Public && !wasPublic {
		wishlistOriginal.PublicHash = uuid.New()
	}

	// Finalize wishlist object
	wishlistOriginal.Description = wishlist.Description
	wishlistOriginal.Name = wishlist.Name
	wishlistOriginal.Claimable = &wishlist.Claimable
	wishlistOriginal.HideClaimers = &wishlist.HideClaimers
	wishlistOriginal.Expires = &wishlist.Expires
	wishlistOriginal.Public = &wishlist.Public
	wishlistOriginal.ID = wishlist_id_int

	if *wishlistOriginal.Public && *wishlistOriginal.Claimable {
		context.JSON(http.StatusBadRequest, gin.H{"error": "A wishlist cannot have claimable wishes and be public to users without accounts."})
		context.Abort()
		return
	}

	// Update wishlist in DB
	wishlistOriginal, err = database.UpdateWishlistInDB(wishlistOriginal)
	if err != nil {
		logger.Log.Error("Failed to update wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update wishlist."})
		context.Abort()
		return
	}

	wishlistObject, err := ConvertWishlistToWishlistObject(wishlistOriginal, &UserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlist to wishlist object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wishlist to wishlist object."})
		context.Abort()
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Wishlist updated.", "wishlist": wishlistObject, "public_url": config.ConfigFile.PoenskelistenExternalURL})
}

func ConvertWishlistCollaboratorToWishlistCollaboratorObject(wishlistCollab models.WishlistCollaborator) (wishlistCollabObject models.WishlistCollaboratorObject, err error) {
	wishlistCollabObject = models.WishlistCollaboratorObject{}

	userObject, err := database.GetUserProfile(wishlistCollab.UserID)
	if err != nil {
		logger.Log.Error("Failed to get user information for user ID '" + wishlistCollab.ID.String() + "'. Returning. Error: " + err.Error())
		return wishlistCollabObject, errors.New("Failed to get user information for user ID '" + wishlistCollab.ID.String() + "'.")
	}

	wishlistCollabObject.User = userObject

	// Prevent double nesting by just including Wihslist ID
	wishlistCollabObject.WishlistID = wishlistCollab.WishlistID

	wishlistCollabObject.CreatedAt = wishlistCollab.CreatedAt
	wishlistCollabObject.DeletedAt = wishlistCollab.DeletedAt
	wishlistCollabObject.Enabled = wishlistCollab.Enabled
	wishlistCollabObject.ID = wishlistCollab.ID
	wishlistCollabObject.UpdatedAt = wishlistCollab.UpdatedAt

	return
}

func ConvertWishlistCollaboratorsToWishlistCollaboratorsObjects(wishlistCollabs []models.WishlistCollaborator) (wishlistCollabObjects []models.WishlistCollaboratorObject, err error) {
	err = nil
	wishlistCollabObjects = []models.WishlistCollaboratorObject{}

	for _, wishlistCollab := range wishlistCollabs {
		wishlistCollabObject, err := ConvertWishlistCollaboratorToWishlistCollaboratorObject(wishlistCollab)
		if err != nil {
			logger.Log.Warn("Failed to get wishlist collaberator object for '" + wishlistCollab.ID.String() + "'. Skipping. Error: " + err.Error())
			continue
		}
		wishlistCollabObjects = append(wishlistCollabObjects, wishlistCollabObject)
	}

	return
}

func ConvertWishlistToWishlistObject(wishlist models.Wishlist, RequestUserID *uuid.UUID) (wishlistObject models.WishlistUser, err error) {
	wishlistObject = models.WishlistUser{}

	groups, err := database.GetGroupMembersFromWishlist(wishlist.ID, wishlist.OwnerID)
	if err != nil {
		return models.WishlistUser{}, err
	}

	groupObjects := ConvertGroupsToGroupObjects(groups)

	// Who is in a group is for its members only, as GetGroup and
	// GetGroupMembers have it. The list may be shared with groups the viewer
	// isn't in: of those, only the name is kept. (The owner is in all of
	// them: GetGroupMembersFromWishlist only returns the owner's groups.)
	viewerGroups := map[uuid.UUID]bool{}
	if RequestUserID != nil {
		mine, err := database.GetGroupsAUserIsAMemberOf(*RequestUserID)
		if err != nil {
			return models.WishlistUser{}, err
		}
		for _, group := range mine {
			viewerGroups[group.ID] = true
		}
	}
	for i := range groupObjects {
		if !viewerGroups[groupObjects[i].ID] {
			groupObjects[i] = models.GroupUser{Name: groupObjects[i].Name, Enabled: groupObjects[i].Enabled, Members: []models.User{}}
		}
	}

	wishlistsCollabs, err := database.GetWishlistCollaboratorsFromWishlist(wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to convert wishlist collaborators. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	wishlistsCollabObjects, err := ConvertWishlistCollaboratorsToWishlistCollaboratorsObjects(wishlistsCollabs)
	if err != nil {
		logger.Log.Error("Failed to convert wishlist collaborators to wishlist collaborator objects. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	owner, err := database.GetUserProfile(wishlist.OwnerID)
	if err != nil {
		logger.Log.Error("Failed to get information of wishlist owner '" + wishlist.OwnerID.String() + "'. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	wishlistObject.CreatedAt = wishlist.CreatedAt
	wishlistObject.Date = wishlist.Date
	wishlistObject.DeletedAt = wishlist.DeletedAt
	wishlistObject.Description = wishlist.Description
	wishlistObject.Enabled = wishlist.Enabled
	wishlistObject.ID = wishlist.ID
	wishlistObject.Members = groupObjects
	wishlistObject.Owner = owner
	wishlistObject.Name = wishlist.Name
	wishlistObject.UpdatedAt = wishlist.UpdatedAt
	wishlistObject.Claimable = wishlist.Claimable
	wishlistObject.HideClaimers = wishlist.HideClaimers
	wishlistObject.Collaborators = wishlistsCollabObjects
	wishlistObject.Expires = wishlist.Expires
	wishlistObject.Public = wishlist.Public
	wishlistObject.PublicHash = wishlist.PublicHash
	wishlistObject.Currency = config.ConfigFile.PoenskelistenCurrency

	// Get wishes
	_, wishes, err := database.GetWishesFromWishlist(wishlist.ID)
	if err != nil {
		logger.Log.Error("Failed to get wishes from database. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	wishObjects, err := ConvertWishesToWishObjects(wishes, RequestUserID)
	if err != nil {
		logger.Log.Error("Failed to convert wishes to wish objects. Returning. Error: " + err.Error())
		return models.WishlistUser{}, err
	}

	// Sort wishes by creation date
	sort.Slice(wishObjects, func(i, j int) bool {
		return wishObjects[j].UpdatedAt.Before(wishObjects[i].UpdatedAt)
	})

	wishlistObject.Wishes = wishObjects

	if len(wishlistObject.Wishes) > 0 {
		var wishUpdatedAt = wishlistObject.Wishes[0].UpdatedAt
		if wishlistObject.UpdatedAt.After(wishUpdatedAt) {
			wishlistObject.WishUpdatedAt = wishlistObject.UpdatedAt
		} else {
			wishlistObject.WishUpdatedAt = wishUpdatedAt
		}
	} else {
		wishlistObject.WishUpdatedAt = wishlistObject.UpdatedAt
	}

	return
}

func ConvertWishlistsToWishlistObjects(wishlists []models.Wishlist, RequestUserID *uuid.UUID) (wishlistObjects []models.WishlistUser, err error) {
	err = nil
	wishlistObjects = []models.WishlistUser{}

	for _, wishlist := range wishlists {
		wishlistObject, err := ConvertWishlistToWishlistObject(wishlist, RequestUserID)
		if err != nil {
			logger.Log.Warn("Failed to get wishlist object for wishlist ID '" + wishlist.ID.String() + "'. Skipping. Error: " + err.Error())
			continue
		}
		wishlistObjects = append(wishlistObjects, wishlistObject)
	}

	return
}

func APICollaborateWishlist(context *gin.Context) {
	// Create groupmembership request
	var wishlist_id = context.Param("wishlist_id")
	var wishlistCollaboratorsRequest models.WishlistCollaboratorCreationRequest

	if !bindJSON(context, &wishlistCollaboratorsRequest) {
		return
	}
	if utilities.HasNilID(wishlistCollaboratorsRequest.Users...) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	if len(wishlistCollaboratorsRequest.Users) < 1 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You must provide one or more users."})
		context.Abort()
		return
	}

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

	for _, userID := range wishlistCollaboratorsRequest.Users {
		wishlistCollaborator := models.WishlistCollaborator{}

		// Verify user exists
		user, err := database.GetUserInformation(userID)
		if errors.Is(err, database.ErrUserNotFound) {
			logger.Log.Error("Failed to find user. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find user."})
			context.Abort()
			return
		} else if err != nil {
			logger.Log.Error("Failed to get user object. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
			context.Abort()
			return
		}

		wishlistCollaborator.UserID = user.ID

		// Verify collaboration doesn't exist
		collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlist_id_int, user.ID)
		if err != nil {
			logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
			context.Abort()
			return
		} else if collaborationStatus {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Wishlist collaboration already exists."})
			context.Abort()
			return
		}

		wishlistOwnerID, err := database.GetWishlistOwner(wishlist_id_int)
		if errors.Is(err, database.ErrWishlistNotFound) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
			context.Abort()
			return
		} else if err != nil {
			logger.Log.Error("Failed to verify wishlist owner. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist owner."})
			context.Abort()
			return
		} else if wishlistOwnerID != UserID {
			context.JSON(http.StatusForbidden, gin.H{"error": "Only the wishlist owner can add collaborators."})
			context.Abort()
			return
		}

		if UserID == user.ID {
			context.JSON(http.StatusBadRequest, gin.H{"error": "The wishlist owner can't be a collaborator."})
			context.Abort()
			return
		}

		wishlistCollaborator.WishlistID = wishlist_id_int
		wishlistCollaborator.ID = uuid.New()

		// Add group membership to database
		err = database.CreateWishlistCollaboratorInDB(wishlistCollaborator)
		if err != nil {
			logger.Log.Error("Failed to save wishlist collaborator. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save wishlist collaborator."})
			context.Abort()
			return
		}

	}
	// The new collaborators now manage the list's wishes.
	releaseLostClaimsOnWishlists(wishlist_id_int)

	// get new wishlist list
	wishlistObjects, err := GetWishlistObjects(UserID)
	if err != nil {
		logger.Log.Error("Failed to get new wishlist objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get new wishlist objects."})
		context.Abort()
		return
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusCreated, gin.H{"message": "Wishlist collaborators added.", "wishlists": wishlistObjects})
}

func APIUnCollaborateWishlist(context *gin.Context) {

	// Create groupmembership request
	var wishlist_id = context.Param("wishlist_id")
	wishlistCollaboratorRequest := models.WishlistCollaboratorDeletionRequest{}
	if !bindJSON(context, &wishlistCollaboratorRequest) {
		return
	}
	if utilities.HasNilID(wishlistCollaboratorRequest.User) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	UserID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID from headers. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get UserID from headers."})
		context.Abort()
		return
	}

	// Parse group id
	wishlist_id_int, err := utilities.ParseID(wishlist_id)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	// Verify collaboration exists
	collaborationStatus, err := database.VerifyWishlistCollaboratorToWishlist(wishlist_id_int, wishlistCollaboratorRequest.User)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist collaborator status."})
		context.Abort()
		return
	} else if !collaborationStatus {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Wishlist collaboration doesn't exist."})
		context.Abort()
		return
	}

	// Verify wishlist is owned by requester
	wishlistOwnerID, err := database.GetWishlistOwner(wishlist_id_int)
	if errors.Is(err, database.ErrWishlistNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to verify wishlist owner. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist owner."})
		context.Abort()
		return
	} else if wishlistOwnerID != UserID {
		context.JSON(http.StatusForbidden, gin.H{"error": "Only the wishlist owner can remove collaborators."})
		context.Abort()
		return
	}

	// Get the collaboration id
	wishlistCollaborator, err := database.GetWishlistCollaboratorByUserIDAndWishlistID(wishlist_id_int, wishlistCollaboratorRequest.User)
	if err != nil {
		logger.Log.Error("Failed to get collaboration in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get collaboration in database."})
		context.Abort()
		return
	}

	// Delete the collaboration
	err = database.DeleteWishlistCollaboratorByWishlistCollaboratorID(wishlistCollaborator.ID)
	if err != nil {
		logger.Log.Error("Failed to remove collaborator in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove collaborator in database."})
		context.Abort()
		return
	}

	// The collaborator is gone whatever happens next: a wish that can't be
	// taken over now stays theirs, and the owner can take it over later
	// from the wishlist, so the answer is still a success.
	message := i18n.N("Wishlist collaborator removed.")
	tookOverAll := true
	if wishlistCollaboratorRequest.TakeOverWishes {
		if err := takeOverWishesOf(UserID, wishlistCollaboratorRequest.User, wishlist_id_int); err != nil {
			logger.Log.Error("Failed to take over the wishes of a removed collaborator. Error: " + err.Error())
			message = i18n.N("The collaborator was removed, but some of their wishes couldn't be taken over. You can take them over from the wishlist.")
			tookOverAll = false
		}
	}

	// get new wishlist list
	wishlistObjects, err := GetWishlistObjects(UserID)
	if err != nil {
		logger.Log.Error("Failed to get new wishlist objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get new wishlist objects."})
		context.Abort()
		return
	}

	// Sort wishlists by creation date
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusCreated, gin.H{"message": message, "took_over_all": tookOverAll, "wishlists": wishlistObjects})
}

// takeOverWishesOf makes ownerID, the wishlist's owner, the owner of every
// wish on it that formerOwnerID added, once they no longer collaborate on it.
// A wish that fails doesn't stop the others; the errors are joined.
func takeOverWishesOf(ownerID uuid.UUID, formerOwnerID uuid.UUID, wishlistID uuid.UUID) error {
	found, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
	if err != nil {
		return err
	} else if !found {
		return database.ErrWishlistNotFound
	}
	_, wishes, err := database.GetWishesFromWishlist(wishlistID)
	if err != nil {
		return err
	}
	var failed []error
	for _, wish := range wishes {
		if wish.OwnerID != formerOwnerID {
			continue
		}
		if _, err := takeOverWish(ownerID, wish, wishlist); err != nil {
			failed = append(failed, fmt.Errorf("wish '%s': %w", wish.ID, err))
		}
	}
	return errors.Join(failed...)
}

// APITransferWishlist hands a wishlist to another user
// (POST /api/auth/wishlists/:wishlist_id/transfer, body {"user_id"}). Only its
// owner may, and only to someone in every one of the owner's groups it is
// shared with: an owner sees and manages a list's sharing through their own
// groups. A group the owner has left doesn't count. The former
// owner stays on as a collaborator. The new owner now manages the list's
// wishes, so their claims on them are released, and they are e-mailed when
// the server has e-mail set up. It answers with the caller's wishlists.
func APITransferWishlist(context *gin.Context) {
	var request models.WishlistTransferRequest
	if !bindJSON(context, &request) {
		return
	}
	if utilities.HasNilID(request.User) {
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

	wishlistID, err := utilities.ParseID(context.Param("wishlist_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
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
	} else if wishlist.OwnerID != userID {
		context.JSON(http.StatusForbidden, gin.H{"error": "Only the wishlist owner can transfer it."})
		context.Abort()
		return
	} else if request.User == userID {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You already own this wishlist."})
		context.Abort()
		return
	}

	newOwner, err := database.GetUserInformation(request.User)
	if errors.Is(err, database.ErrUserNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find user."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to get user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	}

	// These checks run before the transaction, as in the collaborate and
	// create handlers: a change between them and the write (the user leaving
	// a group, another list of that name) is an accepted race.
	//
	// Only someone already connected to the owner can receive the list, and
	// that is checked first: the name refusal tells whether the user owns a
	// list of that name, so only people the owner shares a group or this
	// list with can ever see it.
	connected, err := database.IsWishlistTransferCandidate(wishlistID, userID, newOwner.ID)
	if err != nil {
		logger.Log.Error("Failed to check the new owner. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check the new owner."})
		context.Abort()
		return
	} else if !connected {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You can only transfer a wishlist to a collaborator on it or someone in one of your groups."})
		context.Abort()
		return
	}

	groups, err := database.GetWishlistGroupsWithoutMember(wishlistID, userID, newOwner.ID)
	if err != nil {
		logger.Log.Error("Failed to get the groups of the wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the groups of the wishlist."})
		context.Abort()
		return
	} else if len(groups) > 0 {
		names := make([]string, 0, len(groups))
		for _, group := range groups {
			names = append(names, group.Name)
		}
		context.JSON(http.StatusBadRequest, gin.H{"error": i18n.T(RequestLanguage(context), "They aren't in every one of your groups the wishlist is shared with: {groups}. Add them to those groups, or take the wishlist out of them, first.", "groups", strings.Join(names, ", "))})
		context.Abort()
		return
	}

	uniqueName, err := database.VerifyUniqueWishlistNameForUser(wishlist.Name, newOwner.ID)
	if err != nil {
		logger.Log.Error("Failed to verify unique wishlist name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique wishlist name."})
		context.Abort()
		return
	} else if !uniqueName {
		context.JSON(http.StatusBadRequest, gin.H{"error": "They already have a wishlist with that name."})
		context.Abort()
		return
	}

	err = database.TransferWishlist(wishlistID, userID, newOwner.ID)
	if errors.Is(err, database.ErrWishlistNotFound) {
		// Deleted or transferred since it was read.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to transfer wishlist. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to transfer the wishlist."})
		context.Abort()
		return
	}

	// Re-check every claim on the list's wishes, the new owner's included:
	// they now manage those wishes, so their own claims are released.
	releaseLostClaimsOnWishlists(wishlistID)
	NotifyWishlistTransferred(wishlistID, userID, newOwner.ID)

	wishlistObjects, err := GetWishlistObjects(userID)
	if err != nil {
		logger.Log.Error("Failed to get new wishlist objects. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get new wishlist objects."})
		context.Abort()
		return
	}
	sort.Slice(wishlistObjects, func(i, j int) bool {
		return wishlistObjects[j].CreatedAt.Before(wishlistObjects[i].CreatedAt)
	})

	context.JSON(http.StatusOK, gin.H{"message": "Wishlist transferred.", "wishlists": wishlistObjects})
}

// APIGetWishlistTransferCandidates lists, for the wishlist's owner, the users
// they can transfer it to: its collaborators and the people in their groups.
func APIGetWishlistTransferCandidates(context *gin.Context) {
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
	} else if wishlist.OwnerID != userID {
		context.JSON(http.StatusForbidden, gin.H{"error": "Only the wishlist owner can transfer it."})
		context.Abort()
		return
	}

	users, err := database.GetWishlistTransferCandidates(wishlistID, userID)
	if err != nil {
		logger.Log.Error("Failed to get the users the wishlist can be transferred to. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the users the wishlist can be transferred to."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"users": users})
}

// NotifyWishlistTransferred e-mails, when the server has e-mail set up, the
// new owner of a wishlist that fromID handed them.
func NotifyWishlistTransferred(wishlistID uuid.UUID, fromID uuid.UUID, toID uuid.UUID) {
	if config.ConfigFile.SMTPEnabled {
		go wishlistTransferNotifier(wishlistID, fromID, toID)
	}
}

// wishlistTransferNotifier is called once a wishlist changes hands; tests
// replace it.
var wishlistTransferNotifier = notifyNewWishlistOwner

// sendWishlistTransferredMail sends the e-mail notifyNewWishlistOwner writes;
// tests replace it.
var sendWishlistTransferredMail = utilities.SendSMTPWishlistTransferred

func notifyNewWishlistOwner(wishlistID uuid.UUID, fromID uuid.UUID, toID uuid.UUID) {
	newOwner, err := database.GetAllUserInformation(toID)
	if err != nil {
		logger.Log.Error("Failed to get the new owner of a transferred wishlist. Error: " + err.Error())
		return
	}
	formerOwner, err := database.GetUserInformationAnyState(fromID)
	if err != nil {
		logger.Log.Error("Failed to get the former owner of a transferred wishlist. Error: " + err.Error())
		return
	}
	found, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get a transferred wishlist. Error: " + err.Error())
		return
	} else if !found {
		return
	}
	if err := sendWishlistTransferredMail(newOwner, wishlist, formerOwner.FirstName+" "+formerOwner.LastName); err != nil {
		logger.Log.Error("Failed to e-mail the new owner of a transferred wishlist. Error: " + err.Error())
	}
}

func GetPublicWishlist(context *gin.Context) {
	// Create wishlist request
	var wishlistHash = context.Param("wishlist_hash")

	// parse wishlist id
	wishlistHashUUID, err := utilities.ParseID(wishlistHash)
	if err != nil {
		logger.Log.Error("Failed to parse wishlist hash. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist hash."})
		context.Abort()
		return
	}

	wishlistFound, wishlist, err := database.GetPublicWishListByWishlistHash(wishlistHashUUID)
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

	wishlistObject, err := ConvertWishlistToWishlistObject(wishlist, nil)
	if err != nil {
		logger.Log.Error("Failed to convert to wishlist object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert to wishlist object."})
		context.Abort()
		return
	}

	// Anyone with the link sees the list, its wishes and the owner's name:
	// nobody else who shares or edits it, and no user ID. A public wishlist
	// can't be claimed either, so a claim on it is left over from before it
	// was made public, and the link holder may be its owner or a
	// collaborator: the public view carries no claim at all.
	wishlistObject.Owner = models.User{FirstName: wishlistObject.Owner.FirstName, LastName: wishlistObject.Owner.LastName}
	wishlistObject.Members = []models.GroupUser{}
	wishlistObject.Collaborators = []models.WishlistCollaboratorObject{}
	for i := range wishlistObject.Wishes {
		wish := &wishlistObject.Wishes[i]
		wish.Owner = models.User{}
		wish.WishlistOwner = models.User{}
		wish.Collaborators = []models.WishlistCollaboratorObject{}
		wish.WishClaim = []models.WishClaimObject{}
	}

	// Sort wishlist wishes by creation date
	sort.Slice(wishlistObject.Wishes, func(i, j int) bool {
		return wishlistObject.Wishes[j].CreatedAt.Before(wishlistObject.Wishes[i].CreatedAt)
	})

	// The currency settings carry the names the signed-in wishlist page gets
	// them under (GetWishesFromWishlist); "padding" is the older name.
	context.JSON(http.StatusOK, gin.H{
		"wishlist":         wishlistObject,
		"message":          "Wishlist retrieved.",
		"currency":         config.ConfigFile.PoenskelistenCurrency,
		"padding":          config.ConfigFile.PoenskelistenCurrencyPad,
		"currency_padding": config.ConfigFile.PoenskelistenCurrencyPad,
		"currency_left":    config.ConfigFile.PoenskelistenCurrencyLeft,
	})
}

// deleteWishlistImages removes the image files of the wishes on a deleted
// wishlist that no other live wishlist shows. The wishlist is already
// deleted, so failures are logged, not fatal.
func deleteWishlistImages(wishlistID uuid.UUID) {
	wishIDs, err := database.GetWishIDsOnlyOnWishlist(wishlistID)
	if err != nil {
		logger.Log.Error("Failed to get wishes of deleted wishlist for image cleanup. Error: " + err.Error())
		return
	}
	for _, wishID := range wishIDs {
		if err := DeleteWishImage(wishID); err != nil {
			logger.Log.Error("Failed to delete image of wish on deleted wishlist. Error: " + err.Error())
		}
	}
}

// optionalQueryID reads an optional ID from the query string. Handlers parse
// it before writing anything, so a bad ID leaves nothing changed.
func optionalQueryID(context *gin.Context, key string) (*uuid.UUID, error) {
	value, okay := context.GetQuery(key)
	if !okay {
		return nil, nil
	}
	id, err := utilities.ParseID(value)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// requireGroupMembership answers 400 and reports false unless the user is in
// the group whose wishlists a handler is about to send back. Handlers call it
// before writing anything, so a refused request leaves nothing changed.
func requireGroupMembership(context *gin.Context, userID uuid.UUID, groupID uuid.UUID) bool {
	isMember, err := database.VerifyUserMembershipToGroup(userID, groupID)
	if err != nil {
		logger.Log.Error("Failed to verify membership to group. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
		context.Abort()
		return false
	} else if !isMember {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not a member of this group."})
		context.Abort()
		return false
	}
	return true
}
