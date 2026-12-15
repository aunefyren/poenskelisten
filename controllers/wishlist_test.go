package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/models"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// wlDo calls a handler directly with an optional JSON body, Authorization
// header and path params, mirroring the pattern in oauth_register_test.go
// and session_test.go.
func wlDo(handler gin.HandlerFunc, method, path, body, authHdr string, params gin.Params) (int, map[string]interface{}) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(method, path, reader)
	if body != "" {
		ctx.Request.Header.Set("Content-Type", "application/json")
	}
	if authHdr != "" {
		ctx.Request.Header.Set("Authorization", authHdr)
	}
	if params != nil {
		ctx.Params = params
	}

	handler(ctx)

	var parsed map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	return w.Code, parsed
}

func wlFutureDate() string {
	return time.Now().Add(72 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
}

func wlPastDate() string {
	return time.Now().Add(-72 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
}

// --- RegisterWishlist ---

func TestRegisterWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Birthday list","description":"stuff","expires":true,"date":"` + wlFutureDate() + `","claimable":true}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	if resp["message"] != "Wishlist created." {
		t.Errorf("message = %v", resp["message"])
	}
}

func TestRegisterWishlistRequiresAuth(t *testing.T) {
	setupControllersDB(t)

	body := `{"name":"Birthday list","expires":false}`
	code, _ := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, "", nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 without auth", code)
	}
}

// A wishlist may have a name of any length, but not none: one of only spaces
// is trimmed to nothing.
func TestRegisterWishlistShortName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Jul","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201 for a short name; body=%v", code, resp)
	}
}

func TestRegisterWishlistBlankName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	for _, name := range []string{"", "   "} {
		raw, _ := json.Marshal(map[string]any{"name": name, "expires": false})
		body := string(raw)
		code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
		if code != 400 || resp["error"] != "The wishlist needs a name." {
			t.Errorf("name %q: status = %d, body=%v; want 400 and the missing-name error", name, code, resp)
		}
		if resp["field"] != "name" {
			t.Errorf("name %q: field = %v, want name", name, resp["field"])
		}
	}
}

func TestRegisterWishlistDuplicateName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Same Name List","expires":false}`
	if code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil); code != 201 {
		t.Fatalf("first create: status = %d, want 201; body=%v", code, resp)
	}
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a duplicate name; body=%v", code, resp)
	}
	if resp["field"] != "name" {
		t.Errorf("field = %v, want name", resp["field"])
	}
}

func TestRegisterWishlistNotMemberOfGroup(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Unshared List","expires":false,"groups":["` + uuid.New().String() + `"]}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 when not a member of the referenced group; body=%v", code, resp)
	}
}

func TestRegisterWishlistPublicAndClaimableConflict(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Public List","expires":false,"public":true,"claimable":true}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for public+claimable; body=%v", code, resp)
	}
}

func TestRegisterWishlistPastDate(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Past Date List","expires":true,"date":"` + wlPastDate() + `"}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a past date; body=%v", code, resp)
	}
}

// --- DeleteWishlist ---

func TestDeleteWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	if resp["message"] != "Wishlist deleted." {
		t.Errorf("message = %v", resp["message"])
	}
}

func TestDeleteWishlistNotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, other.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner delete; body=%v", code, resp)
	}
}

func TestDeleteWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/not-a-uuid", "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist_id; body=%v", code, resp)
	}
}

func TestDeleteWishlistWithGroupQuery(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String()+"?group="+group.ID.String(), "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
}

// --- GetWishlist ---

func TestGetWishlistAsOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	if resp["message"] != "Wishlist retrieved." {
		t.Errorf("message = %v", resp["message"])
	}
}

func TestGetWishlistAsGroupMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, member.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200 for a shared group member; body=%v", code, resp)
	}
}

// A collaborator who is in none of the list's groups can read the list and
// its wishes, as they can edit them, but not its claims, nor any other list,
// nor this one once removed or once the list is deleted.
func TestCollaboratorsCanReadTheirWishlist(t *testing.T) {
	setupControllersDB(t)
	owner, collaborator, member := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := makeClaimable(t, createTestWishlist(t, owner.ID))
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wishTestSeedClaim(t, wish.ID, member.ID)
	other := createTestWishlist(t, owner.ID)

	read := func(userID uuid.UUID, wishlistID uuid.UUID, wishID uuid.UUID) []int {
		header := authHeader(t, userID, false)
		listCode, list := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlistID.String(), "", header, wishlistTestParams(wishlistID))
		wishesCode, wishes := wlDo(GetWishesFromWishlist, "GET", "/api/auth/wishes?wishlist="+wishlistID.String(), "", header, nil)
		wishCode, one := wlDo(APIGetWish, "GET", "/api/auth/wishes/"+wishID.String(), "", header, gin.Params{{Key: "wish_id", Value: wishID.String()}})
		for _, resp := range []map[string]interface{}{list, wishes, one} {
			if raw, _ := json.Marshal(resp); strings.Contains(string(raw), member.ID.String()) {
				t.Errorf("a collaborator saw the claim: %s", raw)
			}
		}
		return []int{listCode, wishesCode, wishCode}
	}

	if codes := read(collaborator.ID, wishlist.ID, wish.ID); codes[0] != 200 || codes[1] != 200 || codes[2] != 200 {
		t.Errorf("collaborator reading their list = %v, want 200 each", codes)
	}
	otherWish := createTestWish(t, owner.ID, other.ID)
	if codes := read(collaborator.ID, other.ID, otherWish.ID); codes[0] != 400 || codes[1] != 400 || codes[2] != 400 {
		t.Errorf("collaborator reading another list = %v, want 400 each", codes)
	}

	removed := createTestUser(t)
	addWishCollaborator(t, wishlist.ID, removed.ID)
	collaboration, err := database.GetWishlistCollaboratorByUserIDAndWishlistID(wishlist.ID, removed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DeleteWishlistCollaboratorByWishlistCollaboratorID(collaboration.ID); err != nil {
		t.Fatal(err)
	}
	if codes := read(removed.ID, wishlist.ID, wish.ID); codes[0] != 400 || codes[1] != 400 || codes[2] != 400 {
		t.Errorf("removed collaborator = %v, want 400 each", codes)
	}

	if err := database.DeleteWishlist(wishlist.ID); err != nil {
		t.Fatal(err)
	}
	if codes := read(collaborator.ID, wishlist.ID, wish.ID); codes[0] != 400 || codes[1] != 400 || codes[2] != 400 {
		t.Errorf("collaborator reading a deleted list = %v, want 400 each", codes)
	}
	if codes := read(member.ID, wishlist.ID, wish.ID); codes[0] != 400 || codes[1] != 400 || codes[2] != 400 {
		t.Errorf("group member reading a deleted list = %v, want 400 each", codes)
	}
}

// A list shared with two groups shows a member of one of them who is in the
// other only by its name, as GetGroup and GetGroupMembers would refuse it.
func TestGetWishlistHidesTheMembersOfOtherGroups(t *testing.T) {
	setupControllersDB(t)
	owner, viewer, outsider := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	mine := createTestGroup(t, owner.ID)
	other := createTestGroup(t, owner.ID)
	for _, membership := range []struct{ group, member uuid.UUID }{
		{mine.ID, owner.ID}, {mine.ID, viewer.ID}, {other.ID, owner.ID}, {other.ID, outsider.ID},
	} {
		addGroupMembership(t, membership.group, membership.member)
	}
	addWishlistMembership(t, wishlist.ID, mine.ID)
	addWishlistMembership(t, wishlist.ID, other.ID)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, viewer.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	groups, _ := resp["wishlist"].(map[string]interface{})["members"].([]interface{})
	if len(groups) != 2 {
		t.Fatalf("groups = %v, want both", groups)
	}
	for _, raw := range groups {
		group := raw.(map[string]interface{})
		members, _ := group["members"].([]interface{})
		switch group["name"] {
		case mine.Name:
			if len(members) != 2 || group["id"] != mine.ID.String() {
				t.Errorf("own group = %v, want its ID and two members", group)
			}
		case other.Name:
			if len(members) != 0 || group["id"] != uuid.Nil.String() || group["description"] != "" {
				t.Errorf("other group = %v, want its name only", group)
			}
		default:
			t.Errorf("unexpected group %v", group)
		}
	}
	raw, _ := json.Marshal(resp)
	if strings.Contains(string(raw), outsider.ID.String()) || strings.Contains(string(raw), other.ID.String()) {
		t.Error("the response names a group the viewer isn't in, or one of its members")
	}
}

func TestGetWishlistForbidden(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, stranger.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an unrelated user; body=%v", code, resp)
	}
}

func TestGetWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	code, _ := wlDo(GetWishlist, "GET", "/api/auth/wishlists/nope", "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "nope"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist_id", code)
	}
}

// --- GetWishlists ---

func TestGetWishlistsNoFilter(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	createTestWishlist(t, owner.ID)
	createTestWishlist(t, owner.ID)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists", "", authHeader(t, owner.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 2 {
		t.Errorf("wishlists = %v, want 2 entries", resp["wishlists"])
	}
}

func TestGetWishlistsGroupFilter(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?group="+group.ID.String(), "", authHeader(t, member.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 1 {
		t.Errorf("wishlists = %v, want 1 entry", resp["wishlists"])
	}
}

func TestGetWishlistsGroupFilterNotMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	group := createTestGroup(t, owner.ID)

	code, _ := wlDo(GetWishlists, "GET", "/api/auth/wishlists?group="+group.ID.String(), "", authHeader(t, stranger.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member group filter", code)
	}
}

func TestGetWishlistsOwnedFilterExcludesGroupOnlyAccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?owned=true", "", authHeader(t, member.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 0 {
		t.Errorf("wishlists = %v, want 0 entries (group access only, not owned/collab)", resp["wishlists"])
	}
}

func TestGetWishlistsExpiredFilter(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	expiredBody := `{"name":"Expired List","expires":false}`
	if code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", expiredBody, authHeader(t, owner.ID, false), nil); code != 201 {
		t.Fatalf("setup: status = %d; body=%v", code, resp)
	}

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?expired=false", "", authHeader(t, owner.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 1 {
		t.Errorf("wishlists = %v, want 1 non-expired entry", resp["wishlists"])
	}
}

func TestGetWishlistsTopLimit(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	for i := 0; i < 5; i++ {
		createTestWishlist(t, owner.ID)
	}

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?top=2", "", authHeader(t, owner.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 2 {
		t.Errorf("wishlists = %v, want top=2 to limit to 2 entries", resp["wishlists"])
	}
}

// --- JoinWishlist ---

func TestJoinWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)

	body := `{"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

func TestJoinWishlistRequiresGroups(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", `{"groups":[]}`, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an empty groups list; body=%v", code, resp)
	}
}

func TestJoinWishlistNotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)

	body := `{"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", body, authHeader(t, other.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner; body=%v", code, resp)
	}
}

func TestJoinWishlistAlreadyMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an existing membership; body=%v", code, resp)
	}
}

// --- RemoveFromWishlist ---

func TestRemoveFromWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

// A ?group= the caller isn't a member of is a caller mistake, so it's a 400 -
// this used to be reported as a 500.
func TestRemoveFromWishlistNotMemberOfQueriedGroup(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave?group="+group.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a group the caller isn't a member of; body=%v", code, resp)
	}
	// The refusal comes before the write, so the list stays in the group.
	if shared, err := database.VerifyGroupMembershipToWishlist(wishlist.ID, group.ID); err != nil || !shared {
		t.Errorf("the list was taken out of the group anyway (shared=%v, err=%v)", shared, err)
	}
}

func TestRemoveFromWishlistFinalListDBFailure(t *testing.T) {
	// Migrate without the WishlistCollaborator table so, after the membership
	// is successfully deleted, the final GetWishlistObjects call (used when no
	// ?group= query param is given) fails while re-listing the user's wishlists.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistMembership{}, &models.Group{}, &models.GroupMembership{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_collaborators table is unavailable; body=%v", code, resp)
	}
}

func TestRemoveFromWishlistNoMembership(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 when the membership doesn't exist; body=%v", code, resp)
	}
}

func TestRemoveFromWishlistNotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave", body, authHeader(t, other.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner; body=%v", code, resp)
	}
}

// --- APIUpdateWishlist ---

func TestAPIUpdateWishlistAsOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"Renamed List","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

func TestAPIUpdateWishlistForbidden(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"Renamed List","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, stranger.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner/non-collaborator; body=%v", code, resp)
	}
}

// A collaborator can edit a wishlist's details, until the owner deletes it:
// deleting leaves the collaboration in place, so the collaborator check must
// refuse the deleted wishlist itself (#173).
func TestAPIUpdateWishlistAsCollaborator(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		name := "live wishlist"
		if deleted {
			name = "deleted wishlist"
		}
		t.Run(name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			if deleted {
				if err := database.DeleteWishlist(wishlist.ID); err != nil {
					t.Fatalf("failed to delete wishlist: %v", err)
				}
			}

			body := `{"name":"Renamed List","expires":false}`
			code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, collaborator.ID, false),
				gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})

			wantCode, wantName := 201, "Renamed List"
			if deleted {
				wantCode, wantName = 400, wishlist.Name
				if resp["error"] != "You can only edit wishlists you own or collaborate on." {
					t.Errorf("error = %v, want the not owner or collaborator answer", resp["error"])
				}
			}
			if code != wantCode {
				t.Fatalf("status = %d, want %d; body=%v", code, wantCode, resp)
			}
			var stored models.Wishlist
			if r := database.Instance.Where("wishlists.id = ?", wishlist.ID).First(&stored); r.Error != nil {
				t.Fatalf("failed to load wishlist: %v", r.Error)
			}
			if stored.Name != wantName {
				t.Errorf("stored name = %q, want %q", stored.Name, wantName)
			}
		})
	}
}

func TestAPIUpdateWishlistShortName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"ab","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201 for a short name; body=%v", code, resp)
	}
	stored, err := database.GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("GetWishlist: %v", err)
	}
	if stored.Name != "ab" {
		t.Errorf("name = %q, want %q", stored.Name, "ab")
	}
}

func TestAPIUpdateWishlistBlankName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"   ","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 || resp["error"] != "The wishlist needs a name." {
		t.Fatalf("status = %d, body=%v; want 400 and the missing-name error", code, resp)
	}
	if resp["field"] != "name" {
		t.Errorf("field = %v, want name", resp["field"])
	}
}

func TestAPIUpdateWishlistPublicAndClaimableConflict(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"` + wishlist.Name + `","expires":false,"public":true,"claimable":true}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for public+claimable; body=%v", code, resp)
	}
}

// --- APICollaborateWishlist / APIUnCollaborateWishlist ---

func TestAPICollaborateWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"users":["` + collaborator.ID.String() + `"]}`
	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

func TestAPICollaborateWishlistRequiresUsers(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", `{"users":[]}`, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an empty users list; body=%v", code, resp)
	}
}

func TestAPICollaborateWishlistNotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"users":["` + collaborator.ID.String() + `"]}`
	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", body, authHeader(t, other.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 403 {
		t.Fatalf("status = %d, want 403 for a non-owner; body=%v", code, resp)
	}
	if resp["error"] != "Only the wishlist owner can add collaborators." {
		t.Fatalf("error = %v, want the add-collaborators refusal", resp["error"])
	}
}

func TestAPICollaborateWishlistSelf(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"users":["` + owner.ID.String() + `"]}`
	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 when the owner adds themselves; body=%v", code, resp)
	}
}

func TestAPIUnCollaborateWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	addBody := `{"users":["` + collaborator.ID.String() + `"]}`
	if code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", addBody, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}}); code != 201 {
		t.Fatalf("setup: status = %d; body=%v", code, resp)
	}

	removeBody := `{"user_id":"` + collaborator.ID.String() + `"}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators/remove", removeBody, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

func TestAPIUnCollaborateWishlistDoesNotExist(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"user_id":"` + stranger.ID.String() + `"}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators/remove", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 when no collaboration exists; body=%v", code, resp)
	}
}

// --- GetPublicWishlist ---

func TestGetPublicWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	restoreConfig(t)
	config.ConfigFile.PoenskelistenCurrency = "kr"
	config.ConfigFile.PoenskelistenCurrencyPad = true
	config.ConfigFile.PoenskelistenCurrencyLeft = true
	owner := createTestUser(t)

	createBody := `{"name":"Public List","expires":false,"public":true,"claimable":false}`
	if code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", createBody, authHeader(t, owner.ID, false), nil); code != 201 {
		t.Fatalf("setup: status = %d, want 201; body=%v", code, resp)
	}

	owned, err := database.GetOwnedWishlists(owner.ID)
	if err != nil || len(owned) != 1 {
		t.Fatalf("failed to look up the created wishlist: %v (found %d)", err, len(owned))
	}
	hash := owned[0].PublicHash.String()

	code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+hash, "", "",
		gin.Params{{Key: "wishlist_hash", Value: hash}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	// The public page places the currency as the signed-in page does, so it
	// gets every currency setting.
	for key, want := range map[string]interface{}{"currency": "kr", "padding": true, "currency_padding": true, "currency_left": true} {
		if resp[key] != want {
			t.Errorf("%s = %v, want %v", key, resp[key], want)
		}
	}
}

func TestGetPublicWishlistNotFound(t *testing.T) {
	setupControllersDB(t)

	code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+uuid.New().String(), "", "",
		gin.Params{{Key: "wishlist_hash", Value: uuid.New().String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an unknown hash; body=%v", code, resp)
	}
}

func TestGetPublicWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)

	code, _ := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/not-a-uuid", "", "",
		gin.Params{{Key: "wishlist_hash", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed hash", code)
	}
}

// --- RegisterWishlist additional branches ---

func TestRegisterWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", `{not-json`, "", nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestRegisterWishlistInvalidDescriptionCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"A nice list","description":"bad \"quote\"","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for disallowed characters in the description; body=%v", code, resp)
	}
}

func TestRegisterWishlistBadDateFormat(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"A nice list","expires":true,"date":"not-a-date"}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed date; body=%v", code, resp)
	}
}

func TestRegisterWishlistWithGroupContextID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)

	body := `{"name":"A nice list","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists?groupContextID="+group.ID.String(), body, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

// Creating a list "from" a group answers with the group's wishlists, claims
// included, so it is refused to anyone outside the group, before the list
// is created.
func TestRegisterWishlistGroupContextNeedsMembership(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, outsider := createTestUser(t), createTestUser(t), createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	addGroupMembership(t, group.ID, claimant.ID)
	shared := makeClaimable(t, createTestWishlist(t, owner.ID))
	addWishlistMembership(t, shared.ID, group.ID)
	wish := createTestWish(t, owner.ID, shared.ID)
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	body := `{"name":"Outsider list","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists?groupContextID="+group.ID.String(), body, authHeader(t, outsider.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member; body=%v", code, resp)
	}
	if raw, _ := json.Marshal(resp); strings.Contains(string(raw), shared.Name) || strings.Contains(string(raw), claimant.ID.String()) {
		t.Errorf("the refusal carries the group's lists: %s", raw)
	}
	if owned, err := database.GetOwnedWishlists(outsider.ID); err != nil || len(owned) != 0 {
		t.Errorf("the outsider's list was created anyway (%d lists, err=%v)", len(owned), err)
	}
}

func TestRegisterWishlistBadGroupContextID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"A nice list","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists?groupContextID=not-a-uuid", body, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed groupContextID; body=%v", code, resp)
	}
}

// --- DeleteWishlist additional branches ---

func TestDeleteWishlistGroupQueryBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String()+"?group=not-a-uuid", "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed group id; body=%v", code, resp)
	}
}

func TestDeleteWishlistGroupQueryNotMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID) // owner not added as a member

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String()+"?group="+group.ID.String(), "", authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a group the caller isn't a member of; body=%v", code, resp)
	}
	// The refusal comes before the write, so the list is still there.
	if _, err := database.GetWishlist(wishlist.ID); err != nil {
		t.Errorf("the list was deleted anyway: %v", err)
	}
}

// --- GetWishlist additional branches ---

func TestGetWishlistRequiresAuth(t *testing.T) {
	setupControllersDB(t)
	wishlist := createTestWishlist(t, createTestUser(t).ID)

	code, _ := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", "",
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 without auth", code)
	}
}

// --- GetWishlists additional branches ---

func TestGetWishlistsRequiresAuth(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(GetWishlists, "GET", "/api/auth/wishlists", "", "", nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 without auth", code)
	}
}

func TestGetWishlistsGroupFilterBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	code, _ := wlDo(GetWishlists, "GET", "/api/auth/wishlists?group=not-a-uuid", "", authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed group id", code)
	}
}

// TestGetWishlistsTopLimitExactlyOneOver covers the boundary case where the
// result count is exactly top+1: the ?top= filter must still truncate.
func TestGetWishlistsTopLimitExactlyOneOver(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	for i := 0; i < 3; i++ {
		createTestWishlist(t, owner.ID)
	}

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?top=2", "", authHeader(t, owner.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 2 {
		t.Fatalf("wishlists = %v, want exactly 2 (top=2 should truncate)", resp["wishlists"])
	}
}

func TestGetWishlistsNotAMemberOfGroupFilter(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	sharedGroup := createTestGroup(t, owner.ID)
	otherGroup := createTestGroup(t, owner.ID)
	addGroupMembership(t, sharedGroup.ID, member.ID)
	addGroupMembership(t, otherGroup.ID, member.ID)

	sharedWishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, sharedWishlist.ID, sharedGroup.ID)
	otherWishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, otherWishlist.ID, otherGroup.ID)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?notAMemberOfGroupID="+sharedGroup.ID.String(), "", authHeader(t, member.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list, ok := resp["wishlists"].([]interface{})
	if !ok || len(list) != 1 {
		t.Errorf("wishlists = %v, want exactly the wishlist not shared via sharedGroup", resp["wishlists"])
	}
}

func TestGetWishlistsNotAMemberOfGroupFilterBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	code, _ := wlDo(GetWishlists, "GET", "/api/auth/wishlists?notAMemberOfGroupID=not-a-uuid", "", authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed notAMemberOfGroupID", code)
	}
}

// --- JoinWishlist additional branches ---

func TestJoinWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+uuid.NewString()+"/join", `{not-json`, "",
		gin.Params{{Key: "wishlist_id", Value: uuid.NewString()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestJoinWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)

	body := `{"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/not-a-uuid/join", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id; body=%v", code, resp)
	}
}

// A wishlist is only shared with groups its owner is in. A group the owner
// isn't in, has left, or that doesn't exist gets the same refusal, and when
// one group of several is refused none is shared.
func TestJoinWishlistOnlyIntoTheOwnersGroups(t *testing.T) {
	setupControllersDB(t)
	owner, other := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	mine := createTestGroup(t, owner.ID)
	addGroupMembership(t, mine.ID, owner.ID)
	foreign := createTestGroup(t, other.ID)
	addGroupMembership(t, foreign.ID, other.ID)
	left := createTestGroup(t, other.ID)
	addGroupMembership(t, left.ID, other.ID)
	membership := addGroupMembership(t, left.ID, owner.ID)
	if err := database.DeleteGroupMembership(membership.ID); err != nil {
		t.Fatal(err)
	}

	for _, groupID := range []uuid.UUID{foreign.ID, left.ID, uuid.New()} {
		body := `{"groups":["` + mine.ID.String() + `","` + groupID.String() + `"]}`
		code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
		if code != 400 || resp["error"] != "You must be a member of the group." {
			t.Errorf("group %s: status = %d, want 400; body=%v", groupID, code, resp)
		}
	}
	for _, groupID := range []uuid.UUID{mine.ID, foreign.ID, left.ID} {
		if shared, err := database.VerifyGroupMembershipToWishlist(wishlist.ID, groupID); err != nil || shared {
			t.Errorf("the wishlist was shared with group %s (err=%v)", groupID, err)
		}
	}
}

// --- RemoveFromWishlist additional branches ---

func TestRemoveFromWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+uuid.NewString()+"/leave", `{not-json`, "",
		gin.Params{{Key: "wishlist_id", Value: uuid.NewString()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestRemoveFromWishlistRequiresAuth(t *testing.T) {
	setupControllersDB(t)
	wishlist := createTestWishlist(t, createTestUser(t).ID)
	body := `{"group_id":"` + uuid.NewString() + `"}`

	code, _ := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave", body, "",
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 without auth", code)
	}
}

func TestRemoveFromWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	body := `{"group_id":"` + uuid.NewString() + `"}`

	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/not-a-uuid/leave", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id; body=%v", code, resp)
	}
}

func TestRemoveFromWishlistWithGroupQuery(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	// Leaving removes the only membership, so use a second membership to keep
	// the wishlist "found" for the subsequent group-scoped listing.
	otherGroup := createTestGroup(t, owner.ID)
	addGroupMembership(t, otherGroup.ID, owner.ID)
	addWishlistMembership(t, wishlist.ID, otherGroup.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/leave?group="+otherGroup.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

// --- APIUpdateWishlist additional branches ---

func TestAPIUpdateWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+uuid.NewString(), `{not-json`, "",
		gin.Params{{Key: "wishlist_id", Value: uuid.NewString()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestAPIUpdateWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	body := `{"name":"Renamed","expires":false}`

	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/not-a-uuid", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id; body=%v", code, resp)
	}
}

func TestAPIUpdateWishlistRequiresAuth(t *testing.T) {
	setupControllersDB(t)
	wishlist := createTestWishlist(t, createTestUser(t).ID)
	body := `{"name":"Renamed","expires":false}`

	code, _ := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, "",
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 without auth", code)
	}
}

func TestAPIUpdateWishlistInvalidDescriptionCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"` + wishlist.Name + `","description":"bad \"quote\"","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for disallowed characters in the description; body=%v", code, resp)
	}
}

func TestAPIUpdateWishlistBadDateFormat(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"` + wishlist.Name + `","expires":true,"date":"not-a-date"}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed date; body=%v", code, resp)
	}
}

func TestAPIUpdateWishlistCollaboratorSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	body := `{"name":"Updated by collaborator","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, collaborator.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}

	// Editing as a collaborator must not hand the wishlist to the collaborator.
	updated, err := database.GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("failed to reload wishlist: %v", err)
	}
	if updated.Name != "Updated by collaborator" {
		t.Errorf("name = %q, want the collaborator's edit to be saved", updated.Name)
	}
	if updated.OwnerID != owner.ID {
		t.Errorf("owner = %v, want the original owner %v", updated.OwnerID, owner.ID)
	}
}

// Names are unique per owner, so a collaborator can't rename a wishlist to
// clash with another of the owner's wishlists...
func TestAPIUpdateWishlistCollaboratorDuplicateOfOwnersName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	ownersOther := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	body := `{"name":"` + ownersOther.Name + `"}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, collaborator.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
}

// ...but may reuse a name the collaborator has on their own profile.
func TestAPIUpdateWishlistCollaboratorMayReuseOwnName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	collaboratorsOwn := createTestWishlist(t, collaborator.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	body := `{"name":"` + collaboratorsOwn.Name + `"}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, collaborator.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
}

func TestAPIUpdateWishlistKeepsPublicLinkOnEdit(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Public = boolPtr(true)
		w.PublicHash = uuid.New()
	})

	body := `{"name":"` + wishlist.Name + `","description":"Only the description changed","public":true}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}

	updated, err := database.GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("failed to reload wishlist: %v", err)
	}
	if updated.PublicHash != wishlist.PublicHash {
		t.Errorf("public hash changed from %v to %v; an ordinary edit must keep shared links working", wishlist.PublicHash, updated.PublicHash)
	}
}

func TestAPIUpdateWishlistRepublishingIssuesNewPublicLink(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Public = boolPtr(false)
		w.PublicHash = uuid.New()
	})

	body := `{"name":"` + wishlist.Name + `","public":true}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}

	updated, err := database.GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("failed to reload wishlist: %v", err)
	}
	if updated.PublicHash == wishlist.PublicHash {
		t.Error("public hash unchanged; re-publishing a private wishlist must revoke the old link")
	}
	if updated.Public == nil || !*updated.Public {
		t.Error("wishlist should now be public")
	}
}

// --- APICollaborateWishlist additional branches ---

func TestAPICollaborateWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+uuid.NewString()+"/collaborators", `{not-json`, "",
		gin.Params{{Key: "wishlist_id", Value: uuid.NewString()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestAPICollaborateWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	body := `{"users":["` + collaborator.ID.String() + `"]}`

	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/not-a-uuid/collaborators", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id; body=%v", code, resp)
	}
}

func TestAPICollaborateWishlistUnknownUser(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	body := `{"users":["` + uuid.NewString() + `"]}`

	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an unknown user; body=%v", code, resp)
	}
}

func TestAPICollaborateWishlistAlreadyCollaborating(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	body := `{"users":["` + collaborator.ID.String() + `"]}`
	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for an existing collaboration; body=%v", code, resp)
	}
}

// --- APIUnCollaborateWishlist additional branches ---

func TestAPIUnCollaborateWishlistBadJSON(t *testing.T) {
	setupControllersDB(t)
	code, _ := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+uuid.NewString()+"/collaborators/remove", `{not-json`, "",
		gin.Params{{Key: "wishlist_id", Value: uuid.NewString()}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestAPIUnCollaborateWishlistBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	body := `{"user_id":"` + uuid.NewString() + `"}`

	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/not-a-uuid/collaborators/remove", body, authHeader(t, owner.ID, false),
		gin.Params{{Key: "wishlist_id", Value: "not-a-uuid"}})
	if code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id; body=%v", code, resp)
	}
}

func TestAPIUnCollaborateWishlistNotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	body := `{"user_id":"` + collaborator.ID.String() + `"}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators/remove", body, authHeader(t, other.ID, false),
		gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}})
	if code != 403 {
		t.Fatalf("status = %d, want 403 for a non-owner; body=%v", code, resp)
	}
	if resp["error"] != "Only the wishlist owner can remove collaborators." {
		t.Fatalf("error = %v, want the remove-collaborators refusal", resp["error"])
	}
}

// --- ConvertWishlistToWishlistObject / GetWishlistObjects branch coverage ---

func TestGetWishlistObjectsIncludesCollaborations(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	objects, err := GetWishlistObjects(collaborator.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 {
		t.Fatalf("objects = %v, want exactly the one wishlist the caller collaborates on", objects)
	}
}

func TestGetAllWishlistObjectsDeduplicatesAcrossAccessPaths(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	wishlist := createTestWishlist(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	// Also make the member a direct collaborator on the same wishlist, so it
	// would appear via two access paths if not deduplicated.
	addWishCollaborator(t, wishlist.ID, member.ID)

	objects, err := GetAllWishlistObjects(member.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 {
		t.Errorf("objects = %v, want exactly 1 (deduplicated across group membership + collaboration)", objects)
	}
}

func TestRegisterWishlistSharedWithGroupSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)

	body := `{"name":"Shared List","expires":false,"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}

	memberships, err := database.GetWishlistsFromGroup(group.ID)
	if err != nil {
		t.Fatalf("failed to list group wishlists: %v", err)
	}
	if len(memberships) != 1 {
		t.Errorf("group wishlist memberships = %v, want 1", memberships)
	}
}

func TestWishlistHandlersDatabaseErrors(t *testing.T) {
	wishlistParam := gin.Params{{Key: "wishlist_id", Value: "00000000-0000-0000-0000-00000000000a"}}
	runDatabaseErrorCases(t, []dbErrorCase{
		{name: "RegisterWishlist", handler: RegisterWishlist, method: "POST", path: "/api/auth/wishlists", body: `{"name":"Birthday list","description":"Desc","date":"` + wlFutureDate() + `"}`},
		{name: "DeleteWishlist", handler: DeleteWishlist, method: "DELETE", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a", params: wishlistParam},
		{name: "GetWishlist", handler: GetWishlist, method: "GET", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a", params: wishlistParam},
		{name: "GetWishlists", handler: GetWishlists, method: "GET", path: "/api/auth/wishlists"},
		{name: "GetWishlists/group", handler: GetWishlists, method: "GET", path: "/api/auth/wishlists?group=00000000-0000-0000-0000-00000000000a"},
		{name: "APICollaborateWishlist", handler: APICollaborateWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/collaborate", body: `{"users":["00000000-0000-0000-0000-00000000000a"]}`, params: wishlistParam},
		{name: "GetWishlists/notAMemberOfGroupID", handler: GetWishlists, method: "GET", path: "/api/auth/wishlists?notAMemberOfGroupID=00000000-0000-0000-0000-00000000000a"},
		{name: "JoinWishlist", handler: JoinWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/join", body: `{"groups":["00000000-0000-0000-0000-00000000000a"]}`, params: wishlistParam},
		{name: "RemoveFromWishlist", handler: RemoveFromWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/remove", body: `{"group_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishlistParam},
		{name: "APIUpdateWishlist", handler: APIUpdateWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a", body: `{"name":"Birthday list","description":"Desc","date":"` + wlFutureDate() + `"}`, params: wishlistParam},
		{name: "APIUnCollaborateWishlist", handler: APIUnCollaborateWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/un-collaborate", body: `{"user_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishlistParam},
		{name: "GetPublicWishlist", handler: GetPublicWishlist, method: "GET", path: "/api/open/wishlists/public/00000000-0000-0000-0000-00000000000a", params: gin.Params{{Key: "wishlist_hash", Value: "00000000-0000-0000-0000-00000000000a"}}},
	})
}

func TestWishlistHandlersRequireAuth(t *testing.T) {
	wishlistParam := gin.Params{{Key: "wishlist_id", Value: "00000000-0000-0000-0000-00000000000a"}}
	runUnauthenticatedCases(t, []dbErrorCase{
		{name: "DeleteWishlist", handler: DeleteWishlist, method: "DELETE", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a", params: wishlistParam},
		{name: "JoinWishlist", handler: JoinWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/join", body: `{"groups":["00000000-0000-0000-0000-00000000000a"]}`, params: wishlistParam},
		{name: "APICollaborateWishlist", handler: APICollaborateWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/collaborate", body: `{"users":["00000000-0000-0000-0000-00000000000a"]}`, params: wishlistParam},
		{name: "APIUnCollaborateWishlist", handler: APIUnCollaborateWishlist, method: "POST", path: "/api/auth/wishlists/00000000-0000-0000-0000-00000000000a/un-collaborate", body: `{"user_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishlistParam},
	})
}

// --- deeper-branch coverage: helpers ---

func wishlistTestParams(id uuid.UUID) gin.Params {
	return gin.Params{{Key: "wishlist_id", Value: id.String()}}
}

// wishlistTestSave applies mutate to wishlist and persists it, for fixtures
// createTestWishlist can't express (expired, public, ...).
func wishlistTestSave(t *testing.T, wishlist models.Wishlist, mutate func(*models.Wishlist)) models.Wishlist {
	t.Helper()
	mutate(&wishlist)
	updated, err := database.UpdateWishlistInDB(wishlist)
	if err != nil {
		t.Fatalf("failed to update wishlist: %v", err)
	}
	return updated
}

// wishlistTestList pulls resp["wishlists"] out as a slice, failing if absent.
func wishlistTestList(t *testing.T, resp map[string]interface{}) []interface{} {
	t.Helper()
	list, ok := resp["wishlists"].([]interface{})
	if !ok {
		t.Fatalf("wishlists = %v, want a list", resp["wishlists"])
	}
	return list
}

// wishlistTestIDs returns the "id" of every wishlist object in list.
func wishlistTestIDs(list []interface{}) map[string]bool {
	ids := map[string]bool{}
	for _, item := range list {
		if obj, ok := item.(map[string]interface{}); ok {
			ids[obj["id"].(string)] = true
		}
	}
	return ids
}

// --- RegisterWishlist deeper branches ---

func TestRegisterWishlistInvalidNameCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", `{"name":"Bad <name> list"}`, authHeader(t, owner.ID, false), nil)
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if owned, _ := database.GetOwnedWishlists(owner.ID); len(owned) != 0 {
		t.Errorf("owned wishlists = %v, want none", owned)
	}
}

func TestRegisterWishlistGroupMembershipCheckDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	failDBOperation(t, "query", "group_memberships", 0)

	body := `{"name":"Shared List","groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestRegisterWishlistCreateDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	failDBOperation(t, "create", "wishlists", 0)

	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", `{"name":"Birthday list"}`, authHeader(t, owner.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
	if owned, _ := database.GetOwnedWishlists(owner.ID); len(owned) != 0 {
		t.Errorf("owned wishlists = %v, want none after a failed create", owned)
	}
}

func TestRegisterWishlistMembershipCreateDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	failDBOperation(t, "create", "wishlist_memberships", 0)

	body := `{"name":"Shared List","groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestRegisterWishlistGroupContextListDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	// First wishlists query is the unique-name check; the second is the
	// group-context re-list.
	failDBOperation(t, "query", "wishlists", 1)

	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists?groupContextID="+group.ID.String(), `{"name":"Birthday list"}`, authHeader(t, owner.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestRegisterWishlistListDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	failDBOperation(t, "query", "wishlists", 1)

	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", `{"name":"Birthday list"}`, authHeader(t, owner.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestRegisterWishlistReturnsNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	existing := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, existing.ID, time.Hour)

	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", `{"name":"Newest list"}`, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 {
		t.Fatalf("wishlists = %v, want 2", list)
	}
	if list[0].(map[string]interface{})["name"] != "Newest list" || list[1].(map[string]interface{})["id"] != existing.ID.String() {
		t.Errorf("wishlists = %v, want the new wishlist first, sorted by creation date", list)
	}
}

// --- DeleteWishlist deeper branches ---

func TestDeleteWishlistUpdateDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	failDBOperation(t, "update", "wishlists", 0)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
	if resp["error"] != "Failed to delete wishlist." {
		t.Errorf("error = %v", resp["error"])
	}
}

func TestDeleteWishlistListDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	// First wishlists query is the ownership check, second is the re-list.
	failDBOperation(t, "query", "wishlists", 1)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestDeleteWishlistGroupQueryMembershipDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	failDBOperation(t, "query", "group_memberships", 0)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String()+"?group="+group.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestDeleteWishlistGroupQueryListDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	failDBOperation(t, "query", "wishlists", 1)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String()+"?group="+group.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
	if resp["error"] != "Failed to get wishlists for group." {
		t.Errorf("error = %v", resp["error"])
	}
}

func TestDeleteWishlistRemainingSortedNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	older := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, older.ID, time.Hour)
	newer := createTestWishlist(t, owner.ID)
	doomed := createTestWishlist(t, owner.ID)

	code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+doomed.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(doomed.ID))
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 || list[0].(map[string]interface{})["id"] != newer.ID.String() || list[1].(map[string]interface{})["id"] != older.ID.String() {
		t.Errorf("wishlists = %v, want [newer, older]", list)
	}
}

// wishlistTestImageDir points wishImageDir at a fresh temp dir for the test.
func wishlistTestImageDir(t *testing.T) string {
	t.Helper()
	orig := wishImageDir
	t.Cleanup(func() { wishImageDir = orig })
	wishImageDir = t.TempDir()
	return wishImageDir
}

func TestDeleteWishlistImageCleanupFailuresAreNotFatal(t *testing.T) {
	t.Run("wish lookup fails", func(t *testing.T) {
		setupControllersDB(t)
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		createTestWish(t, owner.ID, wishlist.ID)
		failDBOperation(t, "query", "wishes", 0)

		code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
		if code != 200 {
			t.Fatalf("status = %d, want 200 (cleanup failure is only logged); body=%v", code, resp)
		}
		if _, err := database.GetWishlist(wishlist.ID); err == nil {
			t.Errorf("wishlist still enabled after delete")
		}
	})

	t.Run("image removal fails", func(t *testing.T) {
		setupControllersDB(t)
		dir := wishlistTestImageDir(t)
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		// A non-empty directory where the image file should be makes
		// os.Remove fail with something other than "not exist".
		blocker := imageFilePath(dir, wish.ID, false)
		if err := os.MkdirAll(filepath.Join(blocker, "child"), 0755); err != nil {
			t.Fatalf("failed to create blocker dir: %v", err)
		}

		code, resp := wlDo(DeleteWishlist, "DELETE", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
		if code != 200 {
			t.Fatalf("status = %d, want 200 (cleanup failure is only logged); body=%v", code, resp)
		}
		if _, err := os.Stat(blocker); err != nil {
			t.Errorf("blocker unexpectedly removed: %v", err)
		}
	})
}

// --- GetWishlist / GetWishlistObject deeper branches ---

func TestGetWishlistGroupMembershipCheckDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner, member := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	failDBOperation(t, "query", "wishlist_memberships", 0)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", authHeader(t, member.ID, false), wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestGetWishlistOwnerDisabled(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	header := authHeader(t, owner.ID, false)
	owner.Enabled = boolPtr(false)
	if _, err := database.UpdateUserInDB(owner); err != nil {
		t.Fatalf("failed to disable owner: %v", err)
	}

	// Ownership is still recorded, but building the object needs the (now
	// disabled) owner's profile.
	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", header, wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if resp["error"] != "Failed to get wishlist object." {
		t.Errorf("error = %v", resp["error"])
	}
}

func TestGetWishlistObjectUnknownWishlist(t *testing.T) {
	setupControllersDB(t)
	_, err := GetWishlistObject(uuid.New(), uuid.New())
	if err != database.ErrWishlistNotFound {
		t.Errorf("err = %v, want ErrWishlistNotFound", err)
	}
}

// --- GetWishlists deeper branches ---

func TestGetWishlistsGroupFilterListDBFailure(t *testing.T) {
	setupControllersDB(t)
	member := createTestUser(t)
	group := createTestGroup(t, member.ID)
	addGroupMembership(t, group.ID, member.ID)
	failDBOperation(t, "query", "wishlists", 0)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?group="+group.ID.String(), "", authHeader(t, member.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
	if resp["error"] != "Failed to get wishlists for group." {
		t.Errorf("error = %v", resp["error"])
	}
}

func TestGetWishlistsOwnedFilterIncludesOwnedAndCollaborations(t *testing.T) {
	setupControllersDB(t)
	caller := createTestUser(t)
	other := createTestUser(t)
	bystander := createTestUser(t)
	group := createTestGroup(t, other.ID)
	addGroupMembership(t, group.ID, caller.ID)

	owned := createTestWishlist(t, caller.ID)
	collab := createTestWishlist(t, other.ID)
	addWishCollaborator(t, collab.ID, caller.ID)
	// Visible via the group and has a collaborator, just not the caller.
	groupOnly := createTestWishlist(t, other.ID)
	addWishlistMembership(t, groupOnly.ID, group.ID)
	addWishCollaborator(t, groupOnly.ID, bystander.ID)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?owned=true", "", authHeader(t, caller.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	ids := wishlistTestIDs(wishlistTestList(t, resp))
	if len(ids) != 2 || !ids[owned.ID.String()] || !ids[collab.ID.String()] {
		t.Errorf("wishlists = %v, want exactly the owned and collaborated wishlists", ids)
	}
}

func TestGetWishlistsNotAMemberOfGroupFilterDBFailure(t *testing.T) {
	setupControllersDB(t)
	caller := createTestUser(t)
	// GetAllWishlistObjects makes three wishlists queries (owned, collab,
	// membership) before the notAMemberOfGroupID lookup.
	failDBOperation(t, "query", "wishlists", 3)

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?notAMemberOfGroupID="+uuid.NewString(), "", authHeader(t, caller.ID, false), nil)
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestGetWishlistsExpiredTrueFilter(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	past := time.Now().Add(-72 * time.Hour)
	expired := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Expires = boolPtr(true)
		w.Date = &past
	})
	future := time.Now().Add(72 * time.Hour)
	wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Expires = boolPtr(true)
		w.Date = &future
	})

	code, resp := wlDo(GetWishlists, "GET", "/api/auth/wishlists?expired=TRUE", "", authHeader(t, owner.ID, false), nil)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	ids := wishlistTestIDs(wishlistTestList(t, resp))
	if len(ids) != 1 || !ids[expired.ID.String()] {
		t.Errorf("wishlists = %v, want only the expired wishlist", ids)
	}
}

// --- GetWishlistObjects / GetAllWishlistObjects deeper branches ---

func TestGetWishlistObjectsCollaborationQueryDBFailure(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	failDBOperation(t, "query", "wishlists", 1)

	if _, err := GetWishlistObjects(user.ID); err == nil {
		t.Fatal("expected an error when the collaboration lookup fails")
	}
}

func TestGetAllWishlistObjectsDBFailures(t *testing.T) {
	cases := []struct {
		name string
		skip int
	}{
		{"collaborations", 1},
		{"memberships", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			user := createTestUser(t)
			failDBOperation(t, "query", "wishlists", c.skip)

			objects, err := GetAllWishlistObjects(user.ID)
			if err == nil {
				t.Fatal("expected an error")
			}
			if len(objects) != 0 {
				t.Errorf("objects = %v, want none on error", objects)
			}
		})
	}
}

func TestGetAllWishlistObjectsDeduplicatesOwnedCollaborations(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	other := createTestUser(t)
	own := createTestWishlist(t, user.ID)
	foreign := createTestWishlist(t, other.ID)
	// A collaborator row on the user's own wishlist (only possible via the DB)
	// must not duplicate it; the foreign one must be added.
	addWishCollaborator(t, own.ID, user.ID)
	addWishCollaborator(t, foreign.ID, user.ID)

	objects, err := GetAllWishlistObjects(user.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 2 {
		t.Errorf("objects = %d, want 2 (own deduplicated + foreign)", len(objects))
	}
}

// --- JoinWishlist deeper branches ---

func TestJoinWishlistDBFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"group lookup", "query", "groups", 0},
		{"group membership check", "query", "group_memberships", 0},
		{"membership check", "query", "wishlist_memberships", 0},
		{"ownership check", "query", "wishlists", 0},
		{"membership create", "create", "wishlist_memberships", 0},
		{"re-list", "query", "wishlists", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			group := createTestGroup(t, owner.ID)
			addGroupMembership(t, group.ID, owner.ID)
			failDBOperation(t, c.op, c.table, c.skip)

			body := `{"groups":["` + group.ID.String() + `"]}`
			code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/join", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 500 {
				t.Fatalf("status = %d, want 500; body=%v", code, resp)
			}
		})
	}
}

func TestJoinWishlistReturnsNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	older := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, older.ID, time.Hour)
	newer := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)

	body := `{"groups":["` + group.ID.String() + `"]}`
	code, resp := wlDo(JoinWishlist, "POST", "/api/auth/wishlists/"+older.ID.String()+"/join", body, authHeader(t, owner.ID, false), wishlistTestParams(older.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 || list[0].(map[string]interface{})["id"] != newer.ID.String() {
		t.Errorf("wishlists = %v, want the newer wishlist first", list)
	}
	if ok, _ := database.VerifyGroupMembershipToWishlist(older.ID, group.ID); !ok {
		t.Error("wishlist membership was not created")
	}
}

// --- RemoveFromWishlist deeper branches ---

func TestRemoveFromWishlistDBFailures(t *testing.T) {
	cases := []struct {
		name     string
		op       string
		table    string
		skip     int
		query    string
		inGroup  bool
		wantCode int
	}{
		{name: "ownership check", op: "query", table: "wishlists", wantCode: 500},
		{name: "membership lookup", op: "query", table: "wishlist_memberships", skip: 1, wantCode: 500},
		{name: "membership delete", op: "update", table: "wishlist_memberships", wantCode: 500},
		{name: "group membership check", op: "query", table: "group_memberships", query: "?group=", wantCode: 500},
		{name: "group re-list", op: "query", table: "wishlists", skip: 1, query: "?group=", inGroup: true, wantCode: 500},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			group := createTestGroup(t, owner.ID)
			addWishlistMembership(t, wishlist.ID, group.ID)
			if c.inGroup {
				addGroupMembership(t, group.ID, owner.ID)
			}
			query := c.query
			if query != "" {
				query += group.ID.String()
			}
			failDBOperation(t, c.op, c.table, c.skip)

			body := `{"group_id":"` + group.ID.String() + `"}`
			code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/remove"+query, body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != c.wantCode {
				t.Fatalf("status = %d, want %d; body=%v", code, c.wantCode, resp)
			}
		})
	}
}

func TestRemoveFromWishlistGroupQueryBadUUID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/remove?group=not-a-uuid", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if resp["error"] != "Failed to parse group ID." {
		t.Errorf("error = %v", resp["error"])
	}
}

func TestRemoveFromWishlistReturnsNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	older := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, older.ID, time.Hour)
	newer := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addWishlistMembership(t, older.ID, group.ID)

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+older.ID.String()+"/remove", body, authHeader(t, owner.ID, false), wishlistTestParams(older.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 || list[0].(map[string]interface{})["id"] != newer.ID.String() {
		t.Errorf("wishlists = %v, want the newer wishlist first", list)
	}
	if ok, _ := database.VerifyGroupMembershipToWishlist(older.ID, group.ID); ok {
		t.Error("wishlist membership still present")
	}
}

// --- APIUpdateWishlist deeper branches ---

func TestAPIUpdateWishlistDBFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
		body  string
	}{
		{"ownership check", "query", "wishlists", 0, `{"name":"Renamed List"}`},
		{"original lookup", "query", "wishlists", 1, `{"name":"Renamed List"}`},
		{"unique name check", "query", "wishlists", 2, `{"name":"Renamed List"}`},
		{"save", "update", "wishlists", 0, `{"name":"Renamed List"}`},
		{"object conversion", "query", "groups", 0, `{"name":"Renamed List"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			failDBOperation(t, c.op, c.table, c.skip)

			code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), c.body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 500 {
				t.Fatalf("status = %d, want 500; body=%v", code, resp)
			}
		})
	}
}

func TestAPIUpdateWishlistInvalidNameCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), `{"name":"Bad <name>"}`, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if got, _ := database.GetWishlist(wishlist.ID); got.Name != wishlist.Name {
		t.Errorf("name = %q, want it unchanged", got.Name)
	}
}

func TestAPIUpdateWishlistDuplicateName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	other := createTestWishlist(t, owner.ID)

	body := `{"name":"` + other.Name + `"}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if resp["error"] != "There is already a wishlist with that name on your profile." {
		t.Errorf("error = %v", resp["error"])
	}
	if resp["field"] != "name" {
		t.Errorf("field = %v, want name", resp["field"])
	}
}

func TestAPIUpdateWishlistSetsDate(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	date := wlFutureDate()

	body := `{"name":"` + wishlist.Name + `","expires":true,"date":"` + date + `"}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	got, err := database.GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("failed to reload wishlist: %v", err)
	}
	want, _ := time.Parse("2006-01-02T15:04:05.000Z", date)
	if got.Date == nil || !got.Date.Equal(want) || got.Expires == nil || !*got.Expires {
		t.Errorf("date = %v, expires = %v; want %v, true", got.Date, got.Expires, want)
	}
}

// --- ConvertWishlist*/collaborator conversion branches ---

func TestConvertWishlistCollaboratorsSkipsUnknownUsers(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	wishlistID := uuid.New()
	collabs := []models.WishlistCollaborator{
		{UserID: uuid.New(), WishlistID: wishlistID},
		{UserID: user.ID, WishlistID: wishlistID},
	}

	objects, err := ConvertWishlistCollaboratorsToWishlistCollaboratorsObjects(collabs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 || objects[0].User.ID != user.ID {
		t.Errorf("objects = %v, want only the existing user", objects)
	}
}

func TestConvertWishlistToWishlistObjectDBFailures(t *testing.T) {
	cases := []struct {
		name  string
		table string
	}{
		{"groups", "groups"},
		{"collaborators", "wishlist_collaborators"},
		{"owner and collaborator users", "users"},
		{"wishes", "wishes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			failDBOperation(t, "query", c.table, 0)

			if _, err := ConvertWishlistToWishlistObject(wishlist, &owner.ID); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestConvertWishlistToWishlistObjectWishUpdatedAt(t *testing.T) {
	t.Run("latest wish is newer than wishlist", func(t *testing.T) {
		setupControllersDB(t)
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wishlist.UpdatedAt = backdateTestRecord(t, &models.Wishlist{}, wishlist.ID, 2*time.Hour)
		wishlist.CreatedAt = wishlist.UpdatedAt
		first := createTestWish(t, owner.ID, wishlist.ID)
		backdateTestRecord(t, &models.Wish{}, first.ID, time.Hour)
		latest := createTestWish(t, owner.ID, wishlist.ID)

		object, err := ConvertWishlistToWishlistObject(wishlist, &owner.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(object.Wishes) != 2 || object.Wishes[0].ID != latest.ID {
			t.Fatalf("wishes = %v, want 2 with the latest first", object.Wishes)
		}
		if !object.WishUpdatedAt.Equal(object.Wishes[0].UpdatedAt) {
			t.Errorf("WishUpdatedAt = %v, want the latest wish's %v", object.WishUpdatedAt, object.Wishes[0].UpdatedAt)
		}
	})

	t.Run("wishlist is newer than its wishes", func(t *testing.T) {
		setupControllersDB(t)
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		backdateTestRecord(t, &models.Wish{}, wish.ID, time.Hour)
		wishlist = wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Description = "touched" })

		object, err := ConvertWishlistToWishlistObject(wishlist, &owner.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(object.Wishes) != 1 {
			t.Fatalf("wishes = %v, want 1", object.Wishes)
		}
		if !object.WishUpdatedAt.Equal(wishlist.UpdatedAt) {
			t.Errorf("WishUpdatedAt = %v, want the wishlist's %v", object.WishUpdatedAt, wishlist.UpdatedAt)
		}
	})
}

func TestConvertWishlistsToWishlistObjectsSkipsFailures(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	good := createTestWishlist(t, owner.ID)
	orphan := models.Wishlist{OwnerID: uuid.New()}
	orphan.ID = uuid.New()

	objects, err := ConvertWishlistsToWishlistObjects([]models.Wishlist{orphan, good}, &owner.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 || objects[0].ID != good.ID {
		t.Errorf("objects = %v, want only the wishlist whose owner exists", objects)
	}
}

// --- APICollaborateWishlist / APIUnCollaborateWishlist deeper branches ---

func TestAPICollaborateWishlistDBFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"collaboration check", "query", "wishlist_collaborators", 0},
		{"owner lookup", "query", "wishlists", 0},
		{"collaborator create", "create", "wishlist_collaborators", 0},
		{"re-list", "query", "wishlists", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			failDBOperation(t, c.op, c.table, c.skip)

			body := `{"users":["` + collaborator.ID.String() + `"]}`
			code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 500 {
				t.Fatalf("status = %d, want 500; body=%v", code, resp)
			}
		})
	}
}

func TestAPICollaborateWishlistReturnsNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	older := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, older.ID, time.Hour)
	newer := createTestWishlist(t, owner.ID)

	body := `{"users":["` + collaborator.ID.String() + `"]}`
	code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+older.ID.String()+"/collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(older.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 || list[0].(map[string]interface{})["id"] != newer.ID.String() {
		t.Errorf("wishlists = %v, want the newer wishlist first", list)
	}
}

func TestAPIUnCollaborateWishlistDBFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"owner lookup", "query", "wishlists", 0},
		{"collaboration lookup", "query", "wishlist_collaborators", 1},
		{"collaboration delete", "update", "wishlist_collaborators", 0},
		{"re-list", "query", "wishlists", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			failDBOperation(t, c.op, c.table, c.skip)

			body := `{"user_id":"` + collaborator.ID.String() + `"}`
			code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 500 {
				t.Fatalf("status = %d, want 500; body=%v", code, resp)
			}
		})
	}
}

func TestAPIUnCollaborateWishlistReturnsNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	older := createTestWishlist(t, owner.ID)
	backdateTestRecord(t, &models.Wishlist{}, older.ID, time.Hour)
	newer := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, older.ID, collaborator.ID)

	body := `{"user_id":"` + collaborator.ID.String() + `"}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+older.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(older.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	list := wishlistTestList(t, resp)
	if len(list) != 2 || list[0].(map[string]interface{})["id"] != newer.ID.String() {
		t.Errorf("wishlists = %v, want the newer wishlist first", list)
	}
	if ok, _ := database.VerifyWishlistCollaboratorToWishlist(older.ID, collaborator.ID); ok {
		t.Error("collaboration still present")
	}
}

// --- GetPublicWishlist deeper branches ---

func wishlistTestPublic(t *testing.T, ownerID uuid.UUID) models.Wishlist {
	t.Helper()
	return wishlistTestSave(t, createTestWishlist(t, ownerID), func(w *models.Wishlist) {
		w.Public = boolPtr(true)
		w.Claimable = boolPtr(false)
		w.PublicHash = uuid.New()
	})
}

func TestGetPublicWishlistConversionDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := wishlistTestPublic(t, owner.ID)
	failDBOperation(t, "query", "groups", 0)

	code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+wishlist.PublicHash.String(), "", "",
		gin.Params{{Key: "wishlist_hash", Value: wishlist.PublicHash.String()}})
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
}

func TestGetPublicWishlistWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := wishlistTestPublic(t, owner.ID)
	first := createTestWish(t, owner.ID, wishlist.ID)
	backdateTestRecord(t, &models.Wish{}, first.ID, time.Hour)
	latest := createTestWish(t, owner.ID, wishlist.ID)

	code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+wishlist.PublicHash.String(), "", "",
		gin.Params{{Key: "wishlist_hash", Value: wishlist.PublicHash.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	obj, _ := resp["wishlist"].(map[string]interface{})
	wishes, _ := obj["wishes"].([]interface{})
	if len(wishes) != 2 || wishes[0].(map[string]interface{})["id"] != latest.ID.String() {
		t.Errorf("wishes = %v, want 2 with the latest first", wishes)
	}
}

// A claim made while the list was claimable stays when it is made public. The
// link holder may be the owner or a collaborator, so the public view carries
// no claim, with or without hidden claimers.
func TestGetPublicWishlistCarriesNoClaims(t *testing.T) {
	for _, hideClaimers := range []bool{false, true} {
		setupControllersDB(t)
		owner, claimant := createTestUser(t), createTestUser(t)
		wishlist := wishlistTestPublic(t, owner.ID)
		wishlist = wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.HideClaimers = boolPtr(hideClaimers) })
		wish := createTestWish(t, owner.ID, wishlist.ID)
		wishTestSeedClaim(t, wish.ID, claimant.ID)

		code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+wishlist.PublicHash.String(), "", "",
			gin.Params{{Key: "wishlist_hash", Value: wishlist.PublicHash.String()}})
		if code != 200 {
			t.Fatalf("hide_claimers=%v: status = %d, want 200; body=%v", hideClaimers, code, resp)
		}
		obj, _ := resp["wishlist"].(map[string]interface{})
		wishes, _ := obj["wishes"].([]interface{})
		if len(wishes) != 1 {
			t.Fatalf("hide_claimers=%v: wishes = %v, want one", hideClaimers, wishes)
		}
		if claims, _ := wishes[0].(map[string]interface{})["wishclaim"].([]interface{}); len(claims) != 0 {
			t.Errorf("hide_claimers=%v: public wish carries claims %v", hideClaimers, claims)
		}
		if raw, _ := json.Marshal(resp); strings.Contains(string(raw), claimant.ID.String()) {
			t.Errorf("hide_claimers=%v: the claimer's ID is in the public response", hideClaimers)
		}
	}
}

// The public link shows the list, its wishes and the owner's name, and no
// one else: not the groups it is shared with, nor collaborators, nor any
// user ID or e-mail address.
func TestGetPublicWishlistShowsOnlyTheOwnersName(t *testing.T) {
	setupControllersDB(t)
	owner, member, collaborator := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := wishlistTestPublic(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	createTestWish(t, collaborator.ID, wishlist.ID)

	code, resp := wlDo(GetPublicWishlist, "GET", "/api/open/wishlists/public/"+wishlist.PublicHash.String(), "", "",
		gin.Params{{Key: "wishlist_hash", Value: wishlist.PublicHash.String()}})
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, resp)
	}
	obj, _ := resp["wishlist"].(map[string]interface{})
	if members, _ := obj["members"].([]interface{}); len(members) != 0 {
		t.Errorf("members = %v, want none", members)
	}
	if collaborators, _ := obj["collaborators"].([]interface{}); len(collaborators) != 0 {
		t.Errorf("collaborators = %v, want none", collaborators)
	}
	if ownerObj, _ := obj["owner"].(map[string]interface{}); ownerObj["first_name"] != owner.FirstName {
		t.Errorf("owner = %v, want the owner's name", ownerObj)
	}
	if wishes, _ := obj["wishes"].([]interface{}); len(wishes) != 1 {
		t.Errorf("wishes = %v, want the one wish", wishes)
	}
	raw, _ := json.Marshal(resp)
	for _, user := range []models.User{owner, member, collaborator} {
		if strings.Contains(string(raw), user.ID.String()) || strings.Contains(string(raw), *user.Email) {
			t.Errorf("the public response names user %s", user.ID)
		}
	}
}

// A real database error while building the wishlist object is a 500; only a
// missing wishlist or owner (TestGetWishlistOwnerDisabled) is a 400.
func TestGetWishlistObjectDBFailure(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	header := authHeader(t, owner.ID, false)
	failDBOperation(t, "query", "users", 0)

	code, resp := wlDo(GetWishlist, "GET", "/api/auth/wishlists/"+wishlist.ID.String(), "", header, wishlistTestParams(wishlist.ID))
	if code != 500 {
		t.Fatalf("status = %d, want 500; body=%v", code, resp)
	}
	if resp["error"] != "Failed to get wishlist object." {
		t.Errorf("error = %v", resp["error"])
	}
}

// The membership is verified, then looked up again to delete it; if it's
// removed in between, the caller gets a 400 rather than a 500.
func TestRemoveFromWishlistMembershipVanishes(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	membership := addWishlistMembership(t, wishlist.ID, group.ID)
	onDBOperation(t, "query", "wishlist_memberships", 1, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishlist_memberships SET enabled = ? WHERE id = ?", false, membership.ID).Error; err != nil {
			t.Errorf("failed to disable membership: %v", err)
		}
	})

	body := `{"group_id":"` + group.ID.String() + `"}`
	code, resp := wlDo(RemoveFromWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/remove", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if resp["error"] != "Failed to find group membership ID." {
		t.Errorf("error = %v", resp["error"])
	}
}

// An owner adding a collaborator to their own deleted wishlist, or anyone
// naming a wishlist that doesn't exist, gets a 400 rather than a 500.
func TestAPICollaborateWishlistDeletedOrMissing(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	deleted := createTestWishlist(t, owner.ID)
	if err := database.DeleteWishlist(deleted.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	body := `{"users":["` + collaborator.ID.String() + `"]}`
	for name, wishlistID := range map[string]uuid.UUID{"deleted": deleted.ID, "missing": uuid.New()} {
		code, resp := wlDo(APICollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlistID.String()+"/collaborators", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlistID))
		if code != 400 {
			t.Errorf("%s: status = %d, want 400; body=%v", name, code, resp)
		} else if resp["error"] != "Failed to find wishlist." {
			t.Errorf("%s: error = %v", name, resp["error"])
		}
	}
	if ok, err := database.VerifyWishlistCollaboratorToWishlist(deleted.ID, collaborator.ID); err != nil || ok {
		t.Errorf("collaboration on deleted wishlist = (%v, %v), want none", ok, err)
	}
}

// A wishlist deleted between the collaborator check and the owner lookup is a
// 400, not a 500.
func TestAPIUnCollaborateWishlistDeletedMidRequest(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	// The collaborator check queries wishlist_collaborators, so the owner
	// lookup is the first query on wishlists.
	onDBOperation(t, "query", "wishlists", 0, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishlists SET enabled = ? WHERE id = ?", false, wishlist.ID).Error; err != nil {
			t.Errorf("failed to disable wishlist: %v", err)
		}
	})

	body := `{"user_id":"` + collaborator.ID.String() + `"}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/collaborators/remove", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Fatalf("status = %d, want 400; body=%v", code, resp)
	}
	if resp["error"] != "Failed to find wishlist." {
		t.Errorf("error = %v", resp["error"])
	}
}

// Removing a collaborator with take_over_wishes makes the wishlist's owner the
// owner of the wishes they added; without it the wishes stay theirs.
func TestAPIUnCollaborateWishlistTakesOverWishes(t *testing.T) {
	for _, takeOver := range []bool{true, false} {
		t.Run(fmt.Sprintf("take_over_wishes=%v", takeOver), func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			other := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			addWishCollaborator(t, wishlist.ID, other.ID)
			added := createTestWish(t, collaborator.ID, wishlist.ID)
			othersWish := createTestWish(t, other.ID, wishlist.ID)

			body := fmt.Sprintf(`{"user_id":"%s","take_over_wishes":%v}`, collaborator.ID, takeOver)
			code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 201 || resp["took_over_all"] != true || resp["message"] != "Wishlist collaborator removed." {
				t.Fatalf("status = %d, want 201, took_over_all and the plain message; body=%v", code, resp)
			}

			want := collaborator.ID
			if takeOver {
				want = owner.ID
			}
			if got := wishOwner(t, added.ID); got != want {
				t.Errorf("owner of the collaborator's wish = %v, want %v", got, want)
			}
			if got := wishOwner(t, othersWish.ID); got != other.ID {
				t.Errorf("another collaborator's wish changed hands to %v", got)
			}
		})
	}
}

// A take-over that fails after the collaborator is removed still answers
// success, saying some wishes weren't taken over: the removal stands, and
// sending it again would only fail.
func TestAPIUnCollaborateWishlistTakeOverFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"wishlist lookup", "query", "wishlists", 1},
		{"wishes lookup", "query", "wishes", 0},
		{"take over", "update", "wishes", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			collaborator := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			createTestWish(t, collaborator.ID, wishlist.ID)
			// Only this one operation fails, so the rest of the answer can
			// still be built.
			calls := 0
			registerDBCallback(t, c.op, func(db *gorm.DB) {
				if db.Statement.Table != c.table {
					return
				}
				calls++
				if calls == c.skip+1 {
					db.AddError(errors.New("injected " + c.op + " failure on " + c.table))
				}
			})

			body := `{"user_id":"` + collaborator.ID.String() + `","take_over_wishes":true}`
			code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
			if code != 201 || resp["took_over_all"] != false || resp["message"] != "The collaborator was removed, but some of their wishes couldn't be taken over. You can take them over from the wishlist." {
				t.Fatalf("status = %d, body=%v; want 201 and the partial take-over message", code, resp)
			}
			if collaborates, err := database.VerifyWishlistCollaboratorToWishlist(wishlist.ID, collaborator.ID); err != nil || collaborates {
				t.Errorf("still a collaborator: %v, %v", collaborates, err)
			}
		})
	}
}

// One wish that can't be taken over doesn't stop the others.
func TestAPIUnCollaborateWishlistTakeOverKeepsGoing(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	first := createTestWish(t, collaborator.ID, wishlist.ID)
	second := createTestWish(t, collaborator.ID, wishlist.ID)
	calls := 0
	registerDBCallback(t, "update", func(db *gorm.DB) {
		if db.Statement.Table != "wishes" {
			return
		}
		calls++
		if calls == 1 {
			db.AddError(errors.New("injected update failure on wishes"))
		}
	})

	body := `{"user_id":"` + collaborator.ID.String() + `","take_over_wishes":true}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 || resp["took_over_all"] != false {
		t.Fatalf("status = %d, body=%v; want 201 and took_over_all false", code, resp)
	}
	owners := []uuid.UUID{wishOwner(t, first.ID), wishOwner(t, second.ID)}
	taken := 0
	for _, o := range owners {
		if o == owner.ID {
			taken++
		}
	}
	if taken != 1 {
		t.Errorf("owners after the take-over = %v, want exactly one wish taken over", owners)
	}
}

// A wish the removed collaborator also keeps on their own list is copied onto
// the wishlist for its owner, and the original stays theirs.
func TestAPIUnCollaborateWishlistTakeOverCopiesWishKeptElsewhere(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, collaborator.ID, wishlist.ID)
	collaboratorsList := createTestWishlist(t, collaborator.ID)
	if err := database.AddWishToWishlist(wish.ID, collaboratorsList.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}

	body := `{"user_id":"` + collaborator.ID.String() + `","take_over_wishes":true}`
	code, resp := wlDo(APIUnCollaborateWishlist, "POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/un-collaborate", body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}

	_, onList, err := database.GetWishesFromWishlist(wishlist.ID)
	if err != nil || len(onList) != 1 || onList[0].ID == wish.ID || onList[0].OwnerID != owner.ID {
		t.Errorf("wishes on the list = %+v (%v), want the owner's copy", onList, err)
	}
	if got := wishOwner(t, wish.ID); got != collaborator.ID {
		t.Errorf("original's owner = %v, want the collaborator", got)
	}
}

// The description is optional: a wishlist can be created without one, and an
// edit can clear it.
func TestRegisterWishlistWithoutDescription(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	body := `{"name":"Birthday list","expires":false}`
	code, resp := wlDo(RegisterWishlist, "POST", "/api/auth/wishlists", body, authHeader(t, owner.ID, false), nil)
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	wishlists, err := database.GetOwnedWishlists(owner.ID)
	if err != nil || len(wishlists) != 1 || wishlists[0].Description != "" {
		t.Errorf("owned wishlists = %+v (%v), want one without a description", wishlists, err)
	}
}

func TestAPIUpdateWishlistClearsDescription(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) { w.Description = "To be removed" })

	body := `{"name":"` + wishlist.Name + `","description":"","expires":false}`
	code, resp := wlDo(APIUpdateWishlist, "PUT", "/api/auth/wishlists/"+wishlist.ID.String(), body, authHeader(t, owner.ID, false), wishlistTestParams(wishlist.ID))
	if code != 201 {
		t.Fatalf("status = %d, want 201; body=%v", code, resp)
	}
	stored, err := database.GetWishlist(wishlist.ID)
	if err != nil || stored.Description != "" {
		t.Errorf("description = %q (%v), want it cleared", stored.Description, err)
	}
}

func transfer(t *testing.T, callerID, wishlistID uuid.UUID, body string) (int, map[string]interface{}) {
	t.Helper()
	return wlDo(APITransferWishlist, "POST", "/api/auth/wishlists/"+wishlistID.String()+"/transfer", body, authHeader(t, callerID, false), wishlistTestParams(wishlistID))
}

func transferBody(userID uuid.UUID) string {
	return `{"user_id":"` + userID.String() + `"}`
}

// shareAGroup puts both users in a new group the wishlist isn't shared
// with, which is enough for one to hand the other a list.
func shareAGroup(t *testing.T, ownerID, userID uuid.UUID) {
	t.Helper()
	group := createTestGroup(t, ownerID)
	addGroupMembership(t, group.ID, ownerID)
	addGroupMembership(t, group.ID, userID)
}

// familyGroup shares the wishlist with a group called Family that the owner
// is in.
func familyGroup(t *testing.T, owner models.User, wishlist models.Wishlist) models.Group {
	t.Helper()
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	if err := database.UpdateGroupValuesByID(group.ID, "Family", ""); err != nil {
		t.Fatal(err)
	}
	addWishlistMembership(t, wishlist.ID, group.ID)
	return group
}

// The new owner takes over the list, stops being a collaborator, and loses
// the claims they held on its wishes; the former owner stays on as a
// collaborator.
func TestAPITransferWishlistSuccess(t *testing.T) {
	setupControllersDB(t)
	owner, newOwner, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, newOwner.ID)
	addWishCollaborator(t, wishlist.ID, newOwner.ID)

	code, resp := transfer(t, owner.ID, wishlist.ID, transferBody(newOwner.ID))
	if code != 200 || resp["message"] != "Wishlist transferred." {
		t.Fatalf("status = %d, body=%v; want 200 and the transferred message", code, resp)
	}
	if got, err := database.GetWishlistOwner(wishlist.ID); err != nil || got != newOwner.ID {
		t.Errorf("owner = %v (%v), want %v", got, err, newOwner.ID)
	}
	if ok, err := database.VerifyWishlistCollaboratorToWishlist(wishlist.ID, owner.ID); err != nil || !ok {
		t.Errorf("former owner a collaborator = %v (%v), want true", ok, err)
	}
	if ok, err := database.VerifyWishlistCollaboratorToWishlist(wishlist.ID, newOwner.ID); err != nil || ok {
		t.Errorf("new owner still a collaborator = %v (%v), want false", ok, err)
	}
	if isOnClaim(t, wish.ID, newOwner.ID) {
		t.Error("the new owner still holds a claim on a wish of their list")
	}
	if len(wishlistTestList(t, resp)) != 1 {
		t.Errorf("wishlists = %v, want the list the former owner now collaborates on", resp["wishlists"])
	}
}

func TestAPITransferWishlistRefusals(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (caller uuid.UUID, wishlistID uuid.UUID, body string)
		want    int
		wantErr string
	}{
		{"not the owner", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			addWishCollaborator(t, wishlist.ID, newOwner.ID)
			return newOwner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 403, "Only the wishlist owner can transfer it."},
		{"to themselves", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			return owner.ID, wishlist.ID, transferBody(owner.ID)
		}, 400, "You already own this wishlist."},
		{"unknown user", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			return owner.ID, wishlist.ID, transferBody(uuid.New())
		}, 400, "Failed to find user."},
		{"unknown wishlist", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			return owner.ID, uuid.New(), transferBody(newOwner.ID)
		}, 400, "Failed to find wishlist."},
		{"no user", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			return owner.ID, wishlist.ID, `{}`
		}, 400, "Failed to parse request."},
		{"not connected", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "You can only transfer a wishlist to a collaborator on it or someone in one of your groups."},
		// Someone the owner shares no group or list with gets the generic
		// refusal before the name is checked, so it can't be used to learn
		// the names of their lists.
		{"not connected, name taken", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			wishlistTestSave(t, createTestWishlist(t, newOwner.ID), func(w *models.Wishlist) { w.Name = wishlist.Name })
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "You can only transfer a wishlist to a collaborator on it or someone in one of your groups."},
		// A removed collaborator isn't connected any more.
		{"former collaborator", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			addWishCollaborator(t, wishlist.ID, newOwner.ID)
			collaboration, err := database.GetWishlistCollaboratorByUserIDAndWishlistID(wishlist.ID, newOwner.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := database.DeleteWishlistCollaboratorByWishlistCollaboratorID(collaboration.ID); err != nil {
				t.Fatal(err)
			}
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "You can only transfer a wishlist to a collaborator on it or someone in one of your groups."},
		{"name taken", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			shareAGroup(t, owner.ID, newOwner.ID)
			wishlistTestSave(t, createTestWishlist(t, newOwner.ID), func(w *models.Wishlist) { w.Name = wishlist.Name })
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "They already have a wishlist with that name."},
		// A collaborator outside the list's group: connected, but refused by
		// the groups check, which comes before the name check.
		{"collaborator not in the list's group, name taken", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			addWishCollaborator(t, wishlist.ID, newOwner.ID)
			wishlistTestSave(t, createTestWishlist(t, newOwner.ID), func(w *models.Wishlist) { w.Name = wishlist.Name })
			familyGroup(t, owner, wishlist)
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "They aren't in every one of your groups the wishlist is shared with: Family. Add them to those groups, or take the wishlist out of them, first."},
		{"in another group, not the list's", func(t *testing.T, owner, newOwner models.User, wishlist models.Wishlist) (uuid.UUID, uuid.UUID, string) {
			shareAGroup(t, owner.ID, newOwner.ID)
			familyGroup(t, owner, wishlist)
			return owner.ID, wishlist.ID, transferBody(newOwner.ID)
		}, 400, "They aren't in every one of your groups the wishlist is shared with: Family. Add them to those groups, or take the wishlist out of them, first."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner, newOwner := createTestUser(t), createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			caller, wishlistID, body := c.prepare(t, owner, newOwner, wishlist)

			code, resp := transfer(t, caller, wishlistID, body)
			if code != c.want || resp["error"] != c.wantErr {
				t.Fatalf("status = %d, body=%v; want %d and %q", code, resp, c.want, c.wantErr)
			}
			if got, err := database.GetWishlistOwner(wishlist.ID); err != nil || got != owner.ID {
				t.Errorf("owner = %v (%v), want it unchanged", got, err)
			}
		})
	}
}

// A group the owner has left, which they can no longer see the list shared
// with, doesn't hold the transfer up.
func TestAPITransferWishlistIgnoresGroupsTheOwnerLeft(t *testing.T) {
	setupControllersDB(t)
	owner, newOwner := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, newOwner.ID)
	left := createTestGroup(t, owner.ID)
	addWishlistMembership(t, wishlist.ID, left.ID)

	if code, resp := transfer(t, owner.ID, wishlist.ID, transferBody(newOwner.ID)); code != 200 {
		t.Fatalf("status = %d, body=%v; want 200", code, resp)
	}
}

func TestAPITransferWishlistBadRequests(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	if code, _ := transfer(t, owner.ID, wishlist.ID, `{nope`); code != 400 {
		t.Errorf("bad JSON: status = %d, want 400", code)
	}
	code, _ := wlDo(APITransferWishlist, "POST", "/", transferBody(uuid.New()), "Bearer nope", wishlistTestParams(wishlist.ID))
	if code != 400 {
		t.Errorf("bad token: status = %d, want 400", code)
	}
	code, resp := wlDo(APITransferWishlist, "POST", "/", transferBody(uuid.New()), authHeader(t, owner.ID, false), wishlistTestParams(uuid.Nil)[:0])
	if code != 400 || resp["error"] != "Failed to parse wishlist ID." {
		t.Errorf("no wishlist ID: status = %d, body=%v", code, resp)
	}
}

// With e-mail set up, the new owner is told who handed them the list.
func TestAPITransferWishlistNotifiesTheNewOwner(t *testing.T) {
	setupControllersDB(t)
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	owner, newOwner := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	shareAGroup(t, owner.ID, newOwner.ID)

	done := make(chan struct{})
	originalNotifier := wishlistTransferNotifier
	t.Cleanup(func() { wishlistTransferNotifier = originalNotifier })
	wishlistTransferNotifier = func(wishlistID, fromID, toID uuid.UUID) {
		notifyNewWishlistOwner(wishlistID, fromID, toID)
		close(done)
	}
	var sentTo, sentList, sentFrom string
	originalSend := sendWishlistTransferredMail
	t.Cleanup(func() { sendWishlistTransferredMail = originalSend })
	sendWishlistTransferredMail = func(user models.User, wishlist models.Wishlist, fromName string) error {
		sentTo, sentList, sentFrom = user.ID.String(), wishlist.ID.String(), fromName
		return nil
	}

	if code, resp := transfer(t, owner.ID, wishlist.ID, transferBody(newOwner.ID)); code != 200 {
		t.Fatalf("status = %d, body=%v", code, resp)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the new owner was never e-mailed")
	}
	if sentTo != newOwner.ID.String() || sentList != wishlist.ID.String() || sentFrom != "Test User" {
		t.Errorf("mail to %s about %s from %q, want %s about %s from \"Test User\"", sentTo, sentList, sentFrom, newOwner.ID, wishlist.ID)
	}
}

func TestNotifyNewWishlistOwnerGivesUpQuietly(t *testing.T) {
	setupControllersDB(t)
	sent := false
	originalSend := sendWishlistTransferredMail
	t.Cleanup(func() { sendWishlistTransferredMail = originalSend })
	sendWishlistTransferredMail = func(models.User, models.Wishlist, string) error { sent = true; return nil }

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	notifyNewWishlistOwner(wishlist.ID, owner.ID, uuid.New()) // unknown new owner
	notifyNewWishlistOwner(wishlist.ID, uuid.New(), owner.ID) // unknown former owner
	notifyNewWishlistOwner(uuid.New(), owner.ID, owner.ID)    // unknown wishlist
	if sent {
		t.Error("an e-mail was sent despite a missing record")
	}
}

func TestAPITransferWishlistInjectedFailures(t *testing.T) {
	cases := []struct {
		name, op, table string
		skip            int
		wantErr         string
	}{
		// skip is how many operations of that kind on the table go through;
		// every one after fails.
		// The 1st wishlists query: GetWishlistByWishlistID.
		{"wishlist lookup", "query", "wishlists", 0, "Failed to get wishlist."},
		// The 1st users query: GetUserInformation.
		{"user lookup", "query", "users", 0, "Failed to get user object."},
		// The 2nd users query: IsWishlistTransferCandidate.
		{"connected check", "query", "users", 1, "Failed to check the new owner."},
		// The 1st groups query: GetWishlistGroupsWithoutMember.
		{"group check", "query", "groups", 0, "Failed to get the groups of the wishlist."},
		// The 2nd wishlists query: VerifyUniqueWishlistNameForUser.
		{"name check", "query", "wishlists", 1, "Failed to verify unique wishlist name."},
		// The 1st wishlists update: the owner change in TransferWishlist.
		{"transfer", "update", "wishlists", 0, "Failed to transfer the wishlist."},
		// From the 3rd wishlists query on: everything after the transfer is
		// written, so GetWishlistObjects fails.
		{"re-list", "query", "wishlists", 2, "Failed to get new wishlist objects."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner, newOwner := createTestUser(t), createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, wishlist.ID, newOwner.ID)
			header := authHeader(t, owner.ID, false)
			failDBOperation(t, c.op, c.table, c.skip)

			code, resp := wlDo(APITransferWishlist, "POST", "/", transferBody(newOwner.ID), header, wishlistTestParams(wishlist.ID))
			if code != 500 || resp["error"] != c.wantErr {
				t.Fatalf("status = %d, body=%v; want 500 and %q", code, resp, c.wantErr)
			}
			// Only re-listing fails after the transfer is written.
			wantOwner := owner.ID
			if c.name == "re-list" {
				wantOwner = newOwner.ID
			}
			// Raw SQL sets no table, so the injected failure lets it through.
			var got string
			if err := database.Instance.Raw("SELECT owner_id FROM wishlists WHERE id = ?", wishlist.ID).Scan(&got).Error; err != nil || got != wantOwner.String() {
				t.Errorf("owner = %v (%v), want %v", got, err, wantOwner)
			}
		})
	}
}

func transferCandidates(t *testing.T, callerID, wishlistID uuid.UUID) (int, map[string]interface{}) {
	t.Helper()
	return wlDo(APIGetWishlistTransferCandidates, "GET", "/api/auth/wishlists/"+wishlistID.String()+"/transfer-candidates", "", authHeader(t, callerID, false), wishlistTestParams(wishlistID))
}

// The owner gets the list's collaborators and the people in their groups,
// and no one else.
func TestAPIGetWishlistTransferCandidates(t *testing.T) {
	setupControllersDB(t)
	owner, collaborator, member, stranger := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	shareAGroup(t, owner.ID, member.ID)

	code, resp := transferCandidates(t, owner.ID, wishlist.ID)
	if code != 200 {
		t.Fatalf("status = %d, body=%v", code, resp)
	}
	users, _ := resp["users"].([]interface{})
	got := map[string]bool{}
	for _, u := range users {
		user := u.(map[string]interface{})
		got[user["id"].(string)] = true
		if user["password"] != nil {
			t.Errorf("user %v isn't redacted", user["id"])
		}
	}
	if len(users) != 2 || !got[collaborator.ID.String()] || !got[member.ID.String()] || got[stranger.ID.String()] {
		t.Errorf("users = %v, want the collaborator and the group member only", got)
	}

	// Nobody connected: an empty list, not null.
	lonely := createTestWishlist(t, stranger.ID)
	code, resp = transferCandidates(t, stranger.ID, lonely.ID)
	if users, ok := resp["users"].([]interface{}); code != 200 || !ok || len(users) != 0 {
		t.Errorf("status = %d, body=%v; want 200 and an empty list", code, resp)
	}
}

func TestAPIGetWishlistTransferCandidatesRefusals(t *testing.T) {
	setupControllersDB(t)
	owner, collaborator := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	if code, resp := transferCandidates(t, collaborator.ID, wishlist.ID); code != 403 || resp["error"] != "Only the wishlist owner can transfer it." {
		t.Errorf("not the owner: status = %d, body=%v; want 403", code, resp)
	}
	if code, resp := transferCandidates(t, owner.ID, uuid.New()); code != 400 || resp["error"] != "Failed to find wishlist." {
		t.Errorf("unknown wishlist: status = %d, body=%v; want 400", code, resp)
	}
	code, resp := wlDo(APIGetWishlistTransferCandidates, "GET", "/", "", "Bearer nope", wishlistTestParams(wishlist.ID))
	if code != 400 || resp["error"] != "Failed to get user ID." {
		t.Errorf("bad token: status = %d, body=%v; want 400", code, resp)
	}
	code, resp = wlDo(APIGetWishlistTransferCandidates, "GET", "/", "", authHeader(t, owner.ID, false), wishlistTestParams(uuid.Nil)[:0])
	if code != 400 || resp["error"] != "Failed to parse wishlist ID." {
		t.Errorf("no wishlist ID: status = %d, body=%v; want 400", code, resp)
	}
}

func TestAPIGetWishlistTransferCandidatesInjectedFailures(t *testing.T) {
	cases := []struct {
		name, table string
		wantErr     string
	}{
		{"wishlist lookup", "wishlists", "Failed to get wishlist."},
		{"candidates", "users", "Failed to get the users the wishlist can be transferred to."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			header := authHeader(t, owner.ID, false)
			failDBOperation(t, "query", c.table, 0)

			code, resp := wlDo(APIGetWishlistTransferCandidates, "GET", "/", "", header, wishlistTestParams(wishlist.ID))
			if code != 500 || resp["error"] != c.wantErr {
				t.Fatalf("status = %d, body=%v; want 500 and %q", code, resp, c.wantErr)
			}
		})
	}
}

// A failed send is only logged.
func TestNotifyNewWishlistOwnerSendFailure(t *testing.T) {
	setupControllersDB(t)
	originalSend := sendWishlistTransferredMail
	t.Cleanup(func() { sendWishlistTransferredMail = originalSend })
	calls := 0
	sendWishlistTransferredMail = func(models.User, models.Wishlist, string) error { calls++; return errors.New("smtp down") }

	owner, newOwner := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, newOwner.ID)
	notifyNewWishlistOwner(wishlist.ID, owner.ID, newOwner.ID)
	if calls != 1 {
		t.Errorf("send called %d times, want 1", calls)
	}
}

// The refusal that names the groups is put together on the server, so it is
// translated there, in the request's language.
func TestAPITransferWishlistGroupsRefusalFollowsTheRequestLanguage(t *testing.T) {
	setupControllersDB(t)
	owner, newOwner, wishlist, _ := claimSetup(t)
	shareAGroup(t, owner.ID, newOwner.ID)
	familyGroup(t, owner, wishlist)

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("POST", "/api/auth/wishlists/"+wishlist.ID.String()+"/transfer", strings.NewReader(transferBody(newOwner.ID)))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	ctx.Request.AddCookie(&http.Cookie{Name: LanguageCookie, Value: "en-GB"})
	ctx.Params = wishlistTestParams(wishlist.ID)
	APITransferWishlist(ctx)

	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := "THEY AREN'T IN EVERY ONE OF YOUR GROUPS THE WISHLIST IS SHARED WITH: Family. ADD THEM TO THOSE GROUPS, OR TAKE THE WISHLIST OUT OF THEM, FIRST."
	if w.Code != 400 || body["error"] != want {
		t.Errorf("status = %d, error = %v; want 400 and %q", w.Code, body["error"], want)
	}
}
