function load_page(result) {

    if(result !== false) {
        
        try {

            var login_data = JSON.parse(result);
            
            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            var user_id = login_data.data.id;
            admin = login_data.data.admin;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            var user_id = 0;
            admin = false;
        }

        showAdminMenu(admin)

    } else {
        var email = ""
        var first_name = ""
        var last_name = ""
    }

    try {
        string_index = document.URL.lastIndexOf('/');
        wishlist_id = document.URL.substring(string_index+1);

        group_id = 0
    }
    catch {
        group_id = 0
        wishlist_id = 0
    }

    var html = `
                <!-- The Modal -->
                <div id="myModal" class="modal closed">
                    <button type="button" class="close" aria-label="${t("Close")}" data-on-click="toggleModal">&times;</button>
                    <div class="modalContent" id="modalContent">
                    </div>
                    <div id="caption"></div>
                </div>

                <div class="" id="front-page">
                    
                    <div class="module">
                    
                        <div class="wishlist-info" id="wishlist-info-box">

                            <div class="loading-icon-wrapper" id="loading-icon-wrapper-wishlist">
                                <img class="loading-icon" src="/assets/loading.svg">
                            </div>

                            <div id="wishlist-title" class="title">
                            </div>

                            <div class="text-body" id="wishlist-description">
                            </div>

                            <div class="text-body" id="wishlist-info">
                            </div>

                            <div class="wishlist-url-wrapper" id="wishlist-url-wrapper" style="display: none;">
                                <div class="wishlist-url-title" id="wishlist-url-title">
                                </div>
                                <div class="wishlist-url" id="wishlist-url">
                                    <span class="wishlist-url-span" id="wishlist-url-span"></span>
                                    <img id="share-wishlist-url-button" class="share-wishlist-url-button clickable hover" src="/assets/copy.svg" style="" title="${t("Click to copy the URL")}" data-on-click="copyPublicLink">
                                </div>
                            </div>

                            <div class="bottom-right-button" id="" style="">
                                <img class="icon-img  clickable" id="collaborators-wishlist" src="/assets/smile.svg" ${onClick('showWishlistCollaboratorsInWishlist', String(wishlist_id), String(user_id))} title="${t("Wishlist collaborators")}" style="margin: 0.25em;">
                                <img class="icon-img  clickable" id="groups-wishlist" src="/assets/users.svg" ${onClick('showGroupsInWishlist', String(wishlist_id), String(user_id))} title="${t("Wishlist groups")}" style="margin: 0.25em; display: none;">
                                <img class="icon-img  clickable" id="edit-wishlist" src="/assets/edit.svg" ${onClick('editWishlist', String(user_id), String(wishlist_id))} title="${t("Edit wishlist")}" style="margin: 0.25em; display: none;">
                                <button type="button" class="icon-button" id="transfer-wishlist" ${onClick('transferWishlist', String(wishlist_id), String(user_id))} aria-label="${t("Transfer wishlist")}" title="${t("Transfer wishlist")}" style="display: none;"><img class="icon-img" src="/assets/arrow-right.svg" alt=""></button>
                                <img class="icon-img  clickable" id="delete-wishlist" src="/assets/trash-2.svg" ${onClick('deleteWishlist', String(wishlist_id), String(user_id))} title="${t("Delete wishlist")}" style="margin: 0.25em; display: none;">
                            </div>

                        </div>

                    </div>

                    <div class="module">

                        <div id="wishlists-title" class="title">
                            ${t("Wishes:")}
                        </div>

                        <div id="wish-sort-controls" class="wish-sort-controls"></div>

                        <div id="wishes-box" class="wishes">
                            <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                                <img class="loading-icon" src="/assets/loading.svg">
                            </div>
                        </div>

                        <div id="wish-input" class="wish-input">
                            <button id="register-button" ${onClick('createWish', String(wishlist_id), String(user_id), '{{.currency}}')} type="" href="/">${t("Create wish")}</button>
                        </div>

                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Lists...");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        
        console.log(wishlist_id);
        console.log(group_id);

        get_wishlist(wishlist_id)
        get_categories(wishlist_id);
        get_wishes(wishlist_id, group_id, user_id);
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function get_wishlist(wishlist_id){

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {

                console.log(result);
                placeWishlist(result.wishlist, result.public_url);

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlist_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeWishlist(wishlist_object, public_url) {

    try {
        document.getElementById("loading-icon-wrapper-wishlist").style.display = "none"
    } catch(e) {
        console.log("Error: " + e)
    }

    newWishButton = document.getElementById("register-button")

    document.getElementById("wishlist-title").innerHTML = escapeHTML(wishlist_object.name)
    document.getElementById("wishlist-description").innerHTML = escapeHTML(wishlist_object.description)
    document.getElementById("wishlist-info").innerHTML = "<br>" + t("By: {name}.", {name: escapeHTML(wishlist_object.owner.first_name + " " + wishlist_object.owner.last_name)})

    try {
        
        var expiration = new Date(Date.parse(wishlist_object.date));
        expiration_string = GetDateString(expiration)

        if(wishlist_object.expires) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Expires: {date}", {date: expiration_string})
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Does not expire.")
        }

        var box = document.getElementById("wishlist-info-box")

        document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_expiration_date}', wishlist_object.date)
        document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_expires}', wishlist_object.expires)

        if(wishlist_object.claimable) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishes are claimable.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_claimable}', "true");
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishes are not claimable.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_claimable}', "false");
        }

        if(wishlist_object.public) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishlist is public to users without accounts.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_public}', "true");

            document.getElementById("wishlist-url-wrapper").style.display = "flex";
            document.getElementById("wishlist-url-title").innerHTML = t("Public URL:");
            document.getElementById("wishlist-url-span").innerHTML = public_url + "/wishlists/public/" + wishlist_object.public_hash;
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishlist is private to shared groups.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_public}', "false");
        }

    } catch(err) {
        console.log("Failed to parse datetime. Error: " + err)
    }

}

// Loads and draws the wishes of a wishlist. Quiet skips the "Loading
// wishes..." notice, which scrolls the page to the top: for a refresh behind
// an open modal.
function get_wishes(wishlist_id, group_id, user_id, quiet){

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {
                clearResponse();
                wishes = result.wishes;
                //console.log(wishes);

                currency = result.currency;
                currency_padding = result.currency_padding;
                currency_left = result.currency_left;
                // The wish form is only there while its modal is open; it is
                // built with the currency otherwise.
                var priceField = document.getElementById("wish_price");
                if(priceField) {
                    priceField.placeholder = t("Wish price in {currency}", {currency: currency});
                }

                placeWishes(wishes, wishlist_id, user_id);

                var collaborator = false;
                for(var i = 0; i < result.collaborators.length; i++) {
                    if(result.collaborators[i] == user_id) {
                        collaborator = true;
                    }
                }

                if(result.owner_id == user_id || collaborator) {
                    show_owner_inputs();
                }

                // Only the owner can hand the wishlist to someone else.
                if(result.owner_id == user_id) {
                    document.getElementById("transfer-wishlist").style.display = "flex";
                }

            }

        } else if(!quiet) {
            info(t("Loading wishes..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishes?wishlist=" + wishlist_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Cache of the last rendered wishes and their render arguments, so the sort
// controls can re-render without re-fetching from the API.
var lastWishes = [];
var lastWishlistId = null;
var lastUserId = null;

// Called by the shared sort controls (categoryFunctions.js) after a change.
function rerenderWishes() {
    placeWishes(lastWishes, lastWishlistId, lastUserId);
}

function placeWishes(wishes_array, wishlist_id, user_id) {

    lastWishes = wishes_array;
    lastWishlistId = wishlist_id;
    lastUserId = user_id;
    renderSortControls(wishes_array);

    var wish_id_array = []

    // Category grouping helpers live in categoryFunctions.js. Each page supplies
    // its own renderer so it can keep its generateWishHtml call signature.
    function renderWishList(list) {
        var listHTML = '';
        for(var j = 0; j < list.length; j++) {
            var function_result = generateWishHtml(list[j], wishlist_id, user_id);
            listHTML += function_result[0];
            if(function_result[1]) {
                wish_id_array.push(list[j].id);
            }
        }
        return listHTML;
    }

    var html = placeWishesGrouped(wishes_array, renderWishList);

    if(wishes_array.length == 0) {
        info(t("Looks like this wishlist is empty..."));

        try {
            document.getElementById("loading-icon-wrapper").style.display = "none"
        } catch(e) {
            console.log("Error: " + e)
        }
    }

    wishlist_object = document.getElementById("wishes-box")
    wishlist_object.innerHTML = html

    if(wish_id_array.length > 0) {
        for(var i = 0; i < wish_id_array.length; i++) {
            GetWishImageThumbail(wish_id_array[i])
        }
    }

}

function generateWishHtml(wish_object, wishlist_id, user_id) {

    var html = '';
    var wish_with_image = false;

    var wishlist_ownerID = wish_object.wishlist_owner.id

    var collaborator = false;
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == user_id) {
            collaborator = true;
            break;
        }
    }

    var wishUpdatedAt = new Date(Date.parse(wish_object.updated_at));
    var wishUpdatedAtString = GetDateString(wishUpdatedAt);

    // Whoever may change the wish never sees its claims, so for them the
    // claimed count is always 0.
    var manages = collaborator || user_id == wishlist_ownerID;
    var quantity = wish_object.quantity ? wish_object.quantity : 1;
    var claimedQuantity = wish_object.claimed_quantity ? wish_object.claimed_quantity : 0;

    if(claimedQuantity >= quantity && !manages && wish_object.wish_claimable) {
        var transparent = " transparent"
    } else {
        var transparent = ""
    }

    html += '<div class="wish-wrapper ' + transparent + '" id="wish_wrapper_' + wish_object.id + '">'

    html += '<div class="wish" id="wish_' + wish_object.id + '">'

    html += `
        <div class="unselectable wish-updatedat" title="${t("Updated at")}">
            <div class="wish-updatedat-date">
                ${wishUpdatedAtString}
            </div>
        </div>
    `;
    
    html += '<div class="wish-title">'
    html += '<div class="profile-icon">'
    html += '<img class="icon-img " src="/assets/gift.svg">'
    html += '</div>'

    html += '<span class="wish-title-text">' + escapeHTML(wish_object.name) + '</span>'

    var price = formatPrice(wish_object.price);
    if(price) {
        html += '<div class="wish-price unselectable" title="' + t("Price") + '">' + price + '</div>'
    }

    html += wishQuantityTagHTML(quantity, claimedQuantity, manages, wish_object.wish_claimable)

    html += '</div>'

    html += '<div class="profile">'

    if(wish_object.note !== "" || wish_object.image) {
        html += `<div class="profile-icon clickable" ${onClick('toggle_wish', String(wish_object.id))} title="${t("Expandable")}">`;

        if(wish_object.image) {
            html += '<img id="wish_' + wish_object.id + '_arrow" class="icon-img " src="/assets/chevron-down.svg">'
        } else {
            html += '<img id="wish_' + wish_object.id + '_arrow" class="icon-img " src="/assets/chevron-right.svg">'
        }

        html += '</div>'
    }

    if(wish_object.url !== "") {
        html += `<div class="profile-icon clickable" ${onClick('openURLModal', wish_object.url)} title="${t("Go to webpage")}">`
        html += '<img class="icon-img " src="/assets/link.svg">'
        html += '</div>'
    }

    if(collaborator || user_id == wishlist_ownerID) {
        // A wish added by someone who no longer collaborates on the list,
        // and so no longer manages it here, can be taken over by the list's
        // owner. Only the owner and the collaborators can put a wish on a
        // list, so a wish here that is neither the owner's nor a current
        // collaborator's was added by someone since removed.
        if(user_id == wishlist_ownerID && wish_object.owner_id.id != user_id && !wishOwnerCollaborates(wish_object)) {
            var addedBy = wish_object.owner_id.first_name + " " + wish_object.owner_id.last_name;
            html += `<button type="button" class="profile-icon clickable icon-button" title="${escapeHTML(t("Added by {name}, who no longer collaborates on this wishlist. Click to take it over.", {name: addedBy}))}" aria-label="${t("Take over this wish")}" ${onClick('takeOverWish', String(wish_object.id), String(wishlist_id), String(user_id), addedBy)}>`;
            html += '<img class="icon-img " src="/assets/user-plus.svg" alt="">'
            html += '</button>'
        }

        // A wish can be on several wishlists its owner manages; the list icon
        // says which and opens the picker that changes them.
        var wishlistCount = wish_object.wishlist_count ? wish_object.wishlist_count : 1;
        var wishlistsTitle = t("Show on other wishlists");
        if(wishlistCount > 1) {
            var otherNames = [];
            for(var k = 0; k < wish_object.wishlists.length; k++) {
                if(wish_object.wishlists[k].id != wishlist_id) {
                    otherNames.push(wish_object.wishlists[k].name);
                }
            }
            var unnamed = wishlistCount - 1 - otherNames.length;
            if(unnamed > 0) {
                otherNames.push(tPlural(unnamed, "{count} wishlist you can't see", "{count} wishlists you can't see"));
            }
            wishlistsTitle = t("Also on: {wishlists}", {wishlists: otherNames.join(", ")});
        }

        html += `<div class="profile-icon clickable wish-wishlists-icon" title="${escapeHTML(wishlistsTitle)}" ${onClick('manageWishWishlists', String(wish_object.id), String(wishlist_id), String(user_id))}>`;
        html += '<img class="icon-img " src="/assets/list.svg">'
        if(wishlistCount > 1) {
            html += '<span class="wish-wishlists-count unselectable">' + wishlistCount + '</span>'
        }
        html += '</div>'

        html += `<div class="profile-icon clickable" title="${t("Edit wish")}" ${onClick('editWish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id))}>`;
        html += '<img class="icon-img " src="/assets/edit.svg">'
        html += '</div>'

        html += `<div class="profile-icon clickable" title="${t("Delete wish")}" ${onClick('deleteWish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id), wishlistCount, wish_object.editable_everywhere !== false)}>`;
        html += '<img class="icon-img " src="/assets/trash-2.svg">'
        html += '</div>'
    } else if(wish_object.wish_claimable) {
        html += claimIconsHTML(wish_object, quantity, claimedQuantity, wishlist_id, group_id, user_id);
    }
    html += '</div>'

    html += '</div>'

    if(wish_object.image) {
        var imageOnlyClass = wish_object.note === "" ? " image-only" : "";
        html += '<div class="wish-note expanded' + imageOnlyClass + '" style="display: grid !important;" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    } else {
        html += '<div class="wish-note collapsed" style="display: none !important;" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    }

    if(wish_object.image) {
        html += `<div class="wish-image-thumbnail clickable" ${onClick('toggle_wish_modal', String(wish_object.id))}>`;
        html += '<img style="width: 100%; height: 100%;" class="wish-image-thumbnail-img" id="wish-image-thumbnail-img-' + wish_object.id  + '" src="/assets/loading.svg">'
        html += '</div>'

        wish_with_image = true
    }

    html += '<div class="wish-note-text">'
    html += escapeHTML(wish_object.note)
    html += '</div>'

    html += '</div>'

    html += '</div>'

    return [html, wish_with_image];

}

function toggle_wish(wishid) {
    wishnote = document.getElementById("wish_" + wishid + "_note");
    wishnotearrow = document.getElementById("wish_" + wishid + "_arrow");

    if(wishnote.classList.contains("collapsed")) {
        wishnote.classList.remove("collapsed")
        wishnote.classList.add("expanded")
        wishnote.style.display = "grid"
        wishnotearrow.src = "/assets/chevron-down.svg"
    } else {
        wishnote.classList.remove("expanded")
        wishnote.classList.add("collapsed")
        wishnote.style.display = "none"
        wishnotearrow.src = "/assets/chevron-right.svg"
    }
}

function show_owner_inputs() {
    wishinput = document.getElementById("wish-input");
    wishinput.style.display = "inline-block"
    wishlistedit = document.getElementById("edit-wishlist");
    wishlistedit.style.display = "flex"
    wishlistDelete = document.getElementById("delete-wishlist");
    wishlistDelete.style.display = "flex"
    wishlistGroups = document.getElementById("groups-wishlist");
    wishlistGroups.style.display = "flex"
}

// The tag beside a wish's name when more than one is wanted: how many the
// owner wants, and for claimers how many are claimed.
function wishQuantityTagHTML(quantity, claimedQuantity, manages, claimable) {
    if(quantity <= 1) {
        return '';
    }
    // Only shown for more than one, but other languages have more plural
    // forms than English's two, so each count still goes through tPlural.
    var text = tPlural(quantity, "{count} wanted", "{count} wanted");
    var title = tPlural(quantity, "The owner wants {count} of this.", "The owner wants {count} of this.");
    if(manages) {
        title = tPlural(quantity, "You want {count} of this.", "You want {count} of this.");
    } else if(claimable) {
        var left = quantity - claimedQuantity;
        text = tPlural(claimedQuantity, "{count} of {quantity} claimed", "{count} of {quantity} claimed", {quantity: quantity});
        title = (left > 0 ? tPlural(left, "{count} of {quantity} can still be claimed.", "{count} of {quantity} can still be claimed.", {quantity: quantity}) : tPlural(quantity, "All {count} are claimed.", "All {count} are claimed."));
    }
    return '<div class="wish-price wish-quantity unselectable" title="' + escapeHTML(title) + '">' + escapeHTML(text) + '</div>';
}

// The claim icons a wish shows someone who may claim it: a lock naming the
// others who are buying it, the viewer's own claim, a "chip in" button for
// each claim its organizer opened to others, and a claim button while any
// are left. Someone already on a claim can't join another or claim again.
function claimIconsHTML(wish_object, quantity, claimedQuantity, wishlist_id, group_id, user_id) {
    var html = '';
    var mine = null;
    var others = [];
    for(var j = 0; j < wish_object.wishclaim.length; j++) {
        var claim = wish_object.wishclaim[j];
        if(claimHasUser(claim, user_id)) {
            mine = claim;
        } else {
            others.push(claim);
        }
    }

    if(others.length > 0) {
        var sentences = [];
        for(var j = 0; j < others.length; j++) {
            sentences.push(claimSentence(others[j], quantity, null));
        }
        var claimedByMessage = sentences.join(" ");
        html += `<div class="profile-icon clickable" title="${escapeHTML(claimedByMessage)}" ${onClick('showAlert', claimedByMessage)}>`
        html += '<img class="icon-img " src="/assets/lock.svg">'
        html += '</div>'
    }

    var left = quantity - claimedQuantity;
    if(mine) {
        var organizer = mine.user.id === user_id;
        var claimed = {claim: claimSentence(mine, quantity, user_id)};
        var title = organizer ? t("{claim} Click to change or unclaim.", claimed) : t("{claim} Click to leave.", claimed);
        html += `<div class="profile-icon clickable" title="${escapeHTML(title)}" ${onClick('change_claim', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id), mine.quantity, mine.quantity + Math.max(left, 0), quantity, organizer, !!mine.open_to_join, claimPartnerNames(mine, user_id), String(wish_object.name))}>`;
        html += '<img class="icon-img " src="/assets/unlock.svg">'
        html += '</div>'
        return html;
    }

    for(var j = 0; j < others.length; j++) {
        if(!others[j].open_to_join) {
            continue;
        }
        var chipInTitle = t("{claim} Chip in?", {claim: claimSentence(others[j], quantity, null)});
        html += `<div class="profile-icon clickable" title="${escapeHTML(chipInTitle)}" ${onClick('join_claim', String(wish_object.id), String(others[j].id), String(wishlist_id), String(user_id), chipInTitle)}>`;
        html += '<img class="icon-img " src="/assets/user-plus.svg">'
        html += '</div>'
    }

    if(left > 0) {
        var claimTitle = quantity > 1 ? tPlural(left, "{count} of {quantity} can still be claimed. Claim this gift", "{count} of {quantity} can still be claimed. Claim this gift", {quantity: quantity}) : t("Claim this gift");
        html += `<div class="profile-icon clickable" title="${escapeHTML(claimTitle)}" ${onClick('claim_wish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id), left, quantity, String(wish_object.name))}>`;
        html += '<img class="icon-img " src="/assets/check.svg">'
        html += '</div>'
    }
    return html;
}

// Whether a user is on a claim, as its organizer or as one who joined it.
function claimHasUser(claim, user_id) {
    if(claim.user.id === user_id) {
        return true;
    }
    var participants = claim.participants ? claim.participants : [];
    for(var k = 0; k < participants.length; k++) {
        if(participants[k].id === user_id) {
            return true;
        }
    }
    return false;
}

// The people on a claim other than the viewer, as names: the names shown,
// and those hidden from the viewer counted as "someone" or "N others".
// you says whether the viewer is on it; plural whether the names stand for
// more than one person.
function claimPeople(claim, viewer_id) {
    var participants = claim.participants && claim.participants.length > 0 ? claim.participants : [claim.user];
    var names = [];
    var hidden = 0;
    var you = false;
    for(var k = 0; k < participants.length; k++) {
        var person = participants[k];
        if(viewer_id && person.id === viewer_id) {
            you = true;
        } else if(person.first_name === "Hidden" && person.last_name === "User") {
            hidden++;
        } else {
            names.push(person.first_name + " " + person.last_name);
        }
    }
    var withOthers = names.length > 0 || you;
    if(hidden == 1) {
        names.push(withOthers ? t("someone else") : t("Someone"));
    } else if(hidden > 1) {
        names.push(withOthers ? tPlural(hidden, "{count} other", "{count} others") : tPlural(hidden, "{count} person", "{count} people"));
    }
    return {names: names, you: you, plural: names.length > 1 || hidden > 1};
}

// Joins names the way the page's language lists them: "A", "A and B" or
// "A, B and C" in English, which keeps the list it had before translation,
// without a comma before "and".
function joinNames(names) {
    if(I18N_LANGUAGE === "en") {
        return names.length > 1 ? names.slice(0, -1).join(", ") + " and " + names[names.length - 1] : names.join("");
    }
    try {
        return new Intl.ListFormat(I18N_LANGUAGE, {style: "long", type: "conjunction"}).format(names);
    } catch(e) {
        return names.join(", ");
    }
}

// "X and Y are buying this." for a claim, with the units it covers when the
// wish wants more than one. Each case is a whole sentence, so a language can
// agree the verb with whoever is buying.
function claimSentence(claim, quantity, viewer_id) {
    var people = claimPeople(claim, viewer_id);
    var params = {names: joinNames(people.names), quantity: quantity};
    if(people.you && people.names.length == 0) {
        return quantity > 1 ? tPlural(claim.quantity, "You are buying {count} of {quantity}.", "You are buying {count} of {quantity}.", params) : t("You are buying this.");
    } else if(people.you) {
        return quantity > 1 ? tPlural(claim.quantity, "You and {names} are buying {count} of {quantity}.", "You and {names} are buying {count} of {quantity}.", params) : t("You and {names} are buying this.", params);
    } else if(people.plural) {
        return quantity > 1 ? tPlural(claim.quantity, "{names} are buying {count} of {quantity}.", "{names} are buying {count} of {quantity}.", params) : t("{names} are buying this.", params);
    }
    return quantity > 1 ? tPlural(claim.quantity, "{names} is buying {count} of {quantity}.", "{names} is buying {count} of {quantity}.", params) : t("{names} is buying this.", params);
}

// The others on the viewer's claim, joined for the claim dialog, or "".
function claimPartnerNames(claim, user_id) {
    return joinNames(claimPeople(claim, user_id).names);
}

// Claims a wish. With more than one left, a dialog asks how many first.
function claim_wish(wish_id, wishlist_id, group_id, user_id, left, quantity, wish_name) {
    if(left > 1) {
        var html = `
            <form action="" ${onSubmit('claim_wish_units', String(wish_id), String(wishlist_id), String(group_id), String(user_id))}>
                <label for="claim_quantity">${escapeHTML(tPlural(left, "{count} of {quantity} “{name}” can still be claimed. How many are you buying?", "{count} of {quantity} “{name}” can still be claimed. How many are you buying?", {quantity: quantity, name: wish_name}))}</label><br>
                <input type="number" name="claim_quantity" id="claim_quantity" min="1" max="${left}" step="1" value="1" autocomplete="off" required />
                <button id="register-button" type="submit" href="/">${t("Claim")}</button>
            </form>
        `;
        toggleModal(html);
        return false;
    }

    if(!confirm(t("Are you sure you want to claim this wish? Other users will not be able to gift the recipient this wish."))) {
        return;
    }
    send_claim("post", wish_id, "/claim", {"quantity": 1}, wishlist_id, user_id, t("Claiming wish..."));
    return false;
}

function claim_wish_units(wish_id, wishlist_id, group_id, user_id) {
    var units = parseInt(document.getElementById("claim_quantity").value, 10);
    if(isNaN(units) || units < 1) {
        alert(t("Choose how many you are buying."));
        return;
    }
    send_claim("post", wish_id, "/claim", {"quantity": units}, wishlist_id, user_id, t("Claiming wish..."));
}

// The viewer's claim: its organizer may change how many it covers (when the
// wish wants more than one) and whether others can chip in, or unclaim;
// anyone else on it may leave.
function change_claim(wish_id, wishlist_id, group_id, user_id, units, most, quantity, organizer, open_to_join, partners, wish_name) {
    var html = '';
    var withWhom = partners ? " " + t("You're buying it with {names}.", {names: partners}) : "";
    if(organizer) {
        html += `<form action="" ${onSubmit('change_claim_units', String(wish_id), String(wishlist_id), String(group_id), String(user_id), quantity > 1)}>`;
        html += `<p class="text-body">${escapeHTML(t("“{name}”.", {name: wish_name}) + withWhom)}</p>`;
        if(quantity > 1) {
            html += `<label for="claim_quantity">${escapeHTML(tPlural(most, "How many are you buying? You can claim up to {count}.", "How many are you buying? You can claim up to {count}."))}</label><br>`;
            html += `<input type="number" name="claim_quantity" id="claim_quantity" min="1" max="${most}" step="1" value="${units}" autocomplete="off" required />`;
        }
        html += `<input class="clickable" type="checkbox" id="claim_open_to_join"${open_to_join ? " checked" : ""}>`;
        html += `<label for="claim_open_to_join" class="clickable">${t("Others can chip in")}</label><br>`;
        html += `<button id="register-button" type="submit" href="/">${t("Save")}</button>`;
        html += `</form>`;
        html += `<p class="text-body clickable" style="text-align: center; text-decoration: underline;" ${onClick('unclaim_wish', String(wish_id), String(wishlist_id), String(group_id), String(user_id))}>${t("Unclaim instead")}</p>`;
    } else {
        html += `<p class="text-body">${escapeHTML(t("You're chipping in on “{name}”.", {name: wish_name}) + withWhom)}</p>`;
        html += `<button id="register-button" type="button" ${onClick('unclaim_wish', String(wish_id), String(wishlist_id), String(group_id), String(user_id))}>${t("Leave this claim")}</button>`;
    }
    toggleModal(html);
    return false;
}

function change_claim_units(wish_id, wishlist_id, group_id, user_id, has_units) {
    var body = {"open_to_join": document.getElementById("claim_open_to_join").checked};
    if(has_units) {
        var units = parseInt(document.getElementById("claim_quantity").value, 10);
        if(isNaN(units) || units < 1) {
            alert(t("Choose how many you are buying."));
            return;
        }
        body.quantity = units;
    }
    send_claim("PATCH", wish_id, "/claim", body, wishlist_id, user_id, t("Updating claim..."));
}

// Joins another's claim that is open to others.
function join_claim(wish_id, claim_id, wishlist_id, user_id, question) {
    if(!confirm(t("{question} You will be buying it together.", {question: question}))) {
        return;
    }
    send_claim("post", wish_id, "/claim/join", {"claim_id": claim_id}, wishlist_id, user_id, t("Joining claim..."));
    return false;
}

function unclaim_wish(wish_id, wishlist_id, group_id, user_id) {
    if(!confirm(t("Are you sure you want to unclaim this wish?"))) {
        return;
    }
    send_claim("post", wish_id, "/claim/leave", {}, wishlist_id, user_id, t("Un-claiming wish..."));
    return false;
}

// Sends a request about a claim of a wish to /auth/wishes/:id<path>
// through the wishlist shown, and redraws the wishes from the answer.
function send_claim(method, wish_id, path, body, wishlist_id, user_id, pending) {
    body.wishlist_id = wishlist_id;
    var form_data = JSON.stringify(body);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }

            if(result.error) {
                error(translateAPIMessage(result.error));
            } else {
                success(translateAPIMessage(result.message));
                toggleModal(false);
                placeWishes(result.wishes, wishlist_id, user_id);
            }
        } else {
            info(pending);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + "auth/wishes/" + wish_id + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function wishOwnerCollaborates(wish_object) {
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == wish_object.owner_id.id) {
            return true;
        }
    }
    return false;
}

// Asks the wishlist's owner before making them the owner of a wish someone
// since removed from its collaborators added to it.
function takeOverWish(wish_id, wishlist_id, user_id, added_by) {
    var html = `
        <form action="" ${onSubmit('takeOverWishTwo', String(wish_id), String(wishlist_id), String(user_id))}>
            <div class="title-two">${t("Take over wish")}</div>
            <p class="text-body">${escapeHTML(t("You become the owner of this wish, added by {name}. If it is also on a wishlist you don't manage, it is copied onto yours instead.", {name: added_by}))}</p>

            <div class="alert alert-danger form-error" id="take-over-error" role="alert" style="display: none;"></div>

            <button id="take-over-submit" type="submit">${t("Take over wish")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;
    toggleModal(html);
    return false;
}

// Shows why the take-over failed inside the form, which stays open.
function showTakeOverError(message) {
    var errorBox = document.getElementById("take-over-error");
    errorBox.textContent = message;
    errorBox.style.display = "block";
    document.getElementById("take-over-submit").disabled = false;
}

function takeOverWishTwo(wish_id, wishlist_id, user_id) {
    var submit = document.getElementById("take-over-submit");
    if(submit.disabled) {
        return false;
    }
    submit.disabled = true;
    document.getElementById("take-over-error").style.display = "none";

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showTakeOverError(t("Could not reach API."));
                return;
            }

            if(result.error) {
                showTakeOverError(translateAPIMessage(result.error));
            } else {
                toggleModal();
                success(translateAPIMessage(result.message));
                placeWishes(result.wishes, wishlist_id, user_id);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishes/" + wish_id + "/wishlists/" + wishlist_id + "/take-over");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function reset_wishlist_info_box(user_id, wishlist_id) {
    var html = `
    <div class="loading-icon-wrapper" id="loading-icon-wrapper-wishlist">
        <img class="loading-icon" src="/assets/loading.svg">
    </div>

    <div id="wishlist-title" class="title">
    </div>

    <div class="text-body" id="wishlist-description">
    </div>

    <div class="text-body" id="wishlist-info">
    </div>

    <div class="wishlist-url-wrapper" id="wishlist-url-wrapper" style="display: none;">
        <div class="wishlist-url-title" id="wishlist-url-title">
        </div>
        <div class="wishlist-url" id="wishlist-url">
            <span class="wishlist-url-span" id="wishlist-url-span"></span>
            <img id="share-wishlist-url-button" class="share-wishlist-url-button clickable hover" src="/assets/copy.svg" style="" title="${t("Click to copy the URL")}" data-on-click="copyPublicLink">
        </div>
    </div>

    <div class="bottom-right-button" id="edit-wishlist" style="display: none;">
        <img class="icon-img  clickable" src="/assets/edit.svg">
    </div>
    `;

    document.getElementById("wishlist-info-box").innerHTML = html;
}

function toggle_wish_modal(wishID) {
    modalHTML = `
        <div class="modalWishImage">
            <img id="modal-img" src="/assets/loading.gif">
        </div>
    `;
    toggleModal(modalHTML);
    GetWishImage(wishID);
}

function GetWishImageThumbail(wishID) {

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {

                PlaceWishImageThumbail(result.image, wishID)
                
            }

        } else {
            // info("Loading week...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "both/wishes/" + wishID + "/image?thumbnail=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;

}

function PlaceWishImageThumbail(imageBase64, wishID) {

    document.getElementById("wish-image-thumbnail-img-" + wishID).src = imageBase64

}

function copyPublicLink() {

    /* Get the text field */
    var copyText = document.getElementById("wishlist-url-span").innerHTML

    /* Copy the text inside the text field */
    navigator.clipboard.writeText(copyText)

    alert(t("URL copied to clipboard."))

}


function removeWishlist(wishlistID, userID) {
    window.location.href = "/wishlists";
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    toggle_wish,
    claim_wish,
    claim_wish_units,
    change_claim,
    change_claim_units,
    join_claim,
    unclaim_wish,
    toggle_wish_modal,
    copyPublicLink,
    takeOverWish,
    takeOverWishTwo,
});
