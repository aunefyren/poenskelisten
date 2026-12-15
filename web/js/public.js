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
        wishlist_hash = document.URL.substring(string_index+1);
    }
    catch {
        wishlist_hash = 0
    }

    var html = `
        <!-- The Modal -->
        <div id="myModal" class="modal">
            <span class="close clickable">&times;</span>
            <img class="modal-content" id="modal-img" src="/assets/loading.gif">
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

            </div>

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("A wishlist shared with you!");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
    } else {
        showLoggedOutMenu();
    }

    getPublicWishlist(wishlist_hash);
}

function getPublicWishlist(wishlist_hash){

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

                currency = result.currency;
                currency_padding = result.padding;
                
                placeWishlist(result.wishlist);
                placeWishes(result.wishlist.wishes)

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "open/wishlists/public/" + wishlist_hash);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeWishlist(wishlist_object) {

    try {
        document.getElementById("loading-icon-wrapper-wishlist").style.display = "none"
    } catch(e) {
        console.log("Error: " + e)
    }

    document.getElementById("wishlist-title").innerHTML = wishlist_object.name
    document.getElementById("wishlist-description").innerHTML = wishlist_object.description
    document.getElementById("wishlist-info").innerHTML += "<br>" + t("By: {name}.", {name: escapeHTML(wishlist_object.owner.first_name + " " + wishlist_object.owner.last_name)})

    try {
        
        var expiration = new Date(Date.parse(wishlist_object.date));
        expiration_string = expiration.toLocaleDateString(dateLocale());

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
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishlist is private to shared groups.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_public}', "false");
        }

    } catch(err) {
        console.log("Failed to parse datetime. Error: " + err)
    }

}

// Cache of the last rendered wishes and their render arguments, so the sort
// controls can re-render without re-fetching from the API.
var lastWishes = [];
var lastWishlistId = null;
var lastGroupId = null;
var lastUserId = null;

// Called by the shared sort controls (categoryFunctions.js) after a change.
function rerenderWishes() {
    placeWishes(lastWishes, lastWishlistId, lastGroupId, lastUserId);
}

function placeWishes(wishes_array, wishlist_id, group_id, user_id) {

    lastWishes = wishes_array;
    lastWishlistId = wishlist_id;
    lastGroupId = group_id;
    lastUserId = user_id;
    renderSortControls(wishes_array);

    var wish_id_array = []

    // Category grouping helpers live in categoryFunctions.js (shared, read-only
    // safe). This page keeps its own generate_wish_html call signature.
    function renderWishList(list) {
        var listHTML = '';
        for(var j = 0; j < list.length; j++) {
            var function_result = generate_wish_html(list[j], wishlist_id, group_id, user_id);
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

function generate_wish_html(wish_object, wishlist_id, group_id, user_id) {
    var html = '';
    var wish_with_image = false;

    var owner_id = wish_object.owner_id.id
    var wishlist_ownerID = wish_object.wishlist_owner.id

    var collaborator = false;
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == user_id) {
            collaborator = true;
            break;
        }
    }

    if(wish_object.wishclaim.length > 0 && user_id != owner_id && !collaborator && wish_object.wish_claimable) {
        var transparent = " transparent"
    } else {
        var transparent = ""
    }

    html += '<div class="wish-wrapper ' + transparent + '" id="wish_wrapper_' + wish_object.id + '">'

    html += '<div class="wish" id="wish_' + wish_object.id + '">'
    
    html += '<div class="wish-title">'
    html += '<div class="profile-icon">'
    html += '<img class="icon-img " src="/assets/gift.svg">'
    html += '</div>'

    html += '<span class="wish-title-text">' + wish_object.name + '</span>'

    if(wish_object.price != 0) {

        var currency_string = currency
        if(currency_padding) {
            currency_string = " " + currency_string;
        }

        html += '<div class="wish-price unselectable" title="' + t("Price") + '">'
        html += wish_object.price + currency_string
        html += '</div>'
    }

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
        html += `<div class="profile-icon clickable" ${onClick('openExternalURL', wish_object.url)} title="${t("Go to webpage")}">`
        html += '<img class="icon-img " src="/assets/link.svg">'
        html += '</div>'
    }

    if(user_id == owner_id || collaborator || user_id == wishlist_ownerID) {
        // Owners and collaborators edit wishes from the wishlist page; the
        // public view has no edit/delete actions.
    } else if(wish_object.wishclaim.length > 0 && wish_object.wish_claimable) {
        for(var j = 0; j < wish_object.wishclaim.length; j++) {
            if(user_id !== wish_object.wishclaim[j].user.id) {
                html += '<div class="profile-icon" title="' + t("Claimed by {name}", {name: escapeHTML(wish_object.wishclaim[j].user.first_name + ' ' + wish_object.wishclaim[j].user.last_name)}) + '">'
                html += '<img class="icon-img " src="/assets/lock.svg">'
                html += '</div>'
            } else {
                html += '<div class="profile-icon clickable" title="' + t("Claimed by you, click to unclaim.") + '">'
                html += `<img class="icon-img " src="/assets/unlock.svg" ${onClick('unclaim_wish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id))})>`;
                html += '</div>'
            }
        }
    } else if(wish_object.wish_claimable) {
        html += `<div class="profile-icon clickable" title="${t("Claim this gift")}" ${onClick('claim_wish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id))}>`;
        html += '<img class="icon-img " src="/assets/check.svg">'
        html += '</div>'
    }
    html += '</div>'

    html += '</div>'

    if(wish_object.image) {
        var imageOnlyClass = wish_object.note === "" ? " image-only" : "";
        html += '<div class="wish-note expanded' + imageOnlyClass + '" style="display: grid !important;" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    } else {
        html += '<div class="wish-note collapsed" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    }

    if(wish_object.image) {
        html += `<div class="wish-image-thumbnail clickable" ${onClick('toggle_wish_modal', String(wish_object.id))}>`;
        html += '<img style="width: 100%; height: 100%;" class="wish-image-thumbnail-img" id="wish-image-thumbnail-img-' + wish_object.id  + '" src="/assets/loading.gif">'
        html += '</div>'

        wish_with_image = true
    }

    html += '<div class="wish-note-text">'
    html += wish_object.note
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

function toggle_wish_modal(wishID) {

    document.getElementById("myModal").style.display = "block";
    GetWishImage(wishID);

}

function GetWishImage(wishID) {

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));

                // Disable modal
                document.getElementById("myModal").style.display = "none";

                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));
                document.getElementById("myModal").style.display = "none";

            } else {

                PlaceWishImageInModal(result.image)
                
            }

        } else {
            // info("Loading week...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "both/wishes/" + wishID + "/image");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;

}

function PlaceWishImageInModal(imageBase64) {

    document.getElementById("modal-img").src = imageBase64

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

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    toggle_wish,
    toggle_wish_modal,
});
