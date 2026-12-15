function createNewWishlist(groupContextID, userID, wishlistObjectBase64) {
    var html = '';

    try {
        var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))
    } catch (error) {
        var now = new Date
        var later = new Date(now.getTime() + (86400000))
        var wishlistDate = later.toISOString().split('T')[0];
        var wishlistObject = {
            "name": "",
            "description" : "",
            "expires": true,
            "date": wishlistDate,
            "claimable": true,
            "hide_claimers": false,
            "public": false
        }
        wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))
    }

    html += `
        <form action="" class="" ${onSubmit('createNewWishlistTwo', String(groupContextID), String(userID), String(wishlistObjectBase64))}>      
            <div class="title-two">${t("Create wishlist")}</div>

            <label class="form-label" for="wishlist_name">${t("Name")}</label>
            <input type="text" name="wishlist_name" id="wishlist_name" placeholder="${t("Wishlist name")}" autocomplete="off" required value="${wishlistObject.name}" />

            <label class="form-label" for="wishlist_description">${t("Description")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <textarea name="wishlist_description" id="wishlist_description" placeholder="${t("Wishlist description")}" autocomplete="off" rows="3">${wishlistObject.description}</textarea>

            <div class="alert alert-danger form-error" id="wishlist-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit">${t("Next")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;

    toggleModal(html);
}

function createNewWishlistTwo(groupContextID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    try {
        var wishlistName = document.getElementById("wishlist_name").value;
        var wishlistDescription = document.getElementById("wishlist_description").value;
        wishlistObject.name = wishlistName
        wishlistObject.description = wishlistDescription

        if(wishlistName.trim() === "") {
            showFormError("wishlist-form-error", t("The wishlist needs a name."));
            document.getElementById("wishlist_name").focus();
            return false;
        }
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }
    
    wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))

    if(wishlistObject.expires && wishlistObject.date) {
        try {
            var wishlist_date_object = new Date(wishlistObject.date)
            var wishlistDate = wishlist_date_object.toISOString().split('T')[0];
        } catch(e) {
            alert(t("Invalid date selected."));
            return;
        }
    } else {
        var now = new Date
        var wishlistDate = now.toISOString().split('T')[0];
    }

    var checkedHTML = ""
    var extendedHTML = "wishlist-date-wrapper-minimized"
    if(wishlistObject.expires) {
        checkedHTML = "checked"
        extendedHTML = "wishlist-date-wrapper-extended"
    }

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createNewWishlist', String(groupContextID), String(userID), String(wishlistObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" class="" ${onSubmit('createNewWishlistThree', String(groupContextID), String(userID), String(wishlistObjectBase64))}>
            <input class="clickable" data-on-click="toggleWishListDate" data-click-args="[&quot;wishlist_date_wrapper_new&quot;]" style="" type="checkbox" id="wishlist_expires" name="wishlist_expires" value="confirm" ${checkedHTML}>
            <label for="wishlist_expires" style="" class="clickable">${t("Does the wishlist expire?")}</label><br>
            
            <div id="wishlist_date_wrapper_new" class="wishlist-date-wrapper ${extendedHTML}" style="margin-top: 1em;">
                <label for="wishlist_date">${t("When does your wishlist expire?")}</label><br>
                <input type="date" name="wishlist_date" id="wishlist_date" placeholder="${t("Wishlist expiration")}" autocomplete="off" value="${wishlistDate}" />
            </div>

            <button id="register-button" type="submit" href="/">${t("Next")}</button>
        </form>
    `;

    toggleModal(html);
}

function createNewWishlistThree(groupContextID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    try {
        var wishlistExpires = document.getElementById("wishlist_expires").checked;
        var wishlistDate = document.getElementById("wishlist_date").value;

        if(wishlistExpires) {
            try {
                var wishlist_date_object = new Date(wishlistDate)
                var wishlistDate = wishlist_date_object.toISOString();
            } catch(e) {
                alert(t("Invalid date selected."));
                return;
            }
        } else {
            var now = new Date
            var wishlistDate = now.toISOString();
        }

        wishlistObject.expires = wishlistExpires
        wishlistObject.date = wishlistDate
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))

    var checkedHTML = ""
    var checkedDisplay = "none"
    if(wishlistObject.claimable) {
        checkedHTML = "checked"
        var checkedDisplay = "flex"
    }
    var checkedTwoHTML = ""
    if(wishlistObject.public) {
        checkedTwoHTML = "checked"
    }
    var checkedThreeHTML = ""
    if(wishlistObject.hide_claimers) {
        checkedThreeHTML = "checked"
    }

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createNewWishlistTwo', String(groupContextID), String(userID), String(wishlistObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" class="" ${onSubmit('createNewWishlistFour', String(groupContextID), String(userID), String(wishlistObjectBase64))}>
            <input class="clickable" data-on-click="ToggleHideClaimersOption" style="" type="checkbox" id="wishlist_claimable" name="wishlist_claimable" value="confirm" ${checkedHTML}>
            <label for="wishlist_claimable" style="margin-bottom: 1em;" class="clickable">${t("Allow users to claim wishes.")}</label><br>

            <input class="clickable" style="display: ${checkedDisplay};" type="checkbox" id="wishlist_hide_claimers" name="wishlist_hide_claimers" value="confirm" ${checkedThreeHTML}>
            <label for="wishlist_hide_claimers" id="wishlist_hide_claimers_label" style="margin-bottom: 1em; display: ${checkedDisplay};" class="clickable">${t("Hide claimers from other claimers.")}</label><br>

            <input class="clickable" data-on-click="publicWishlistCheck" style="" type="checkbox" id="wishlist_public" name="wishlist_public" value="confirm" ${checkedTwoHTML}>
            <label for="wishlist_public" style="margin-bottom: 1em;" class="clickable">${t("Make this wishlist public and shareable.")}</label><br>
            
            <button id="register-button" type="submit" href="/">${t("Next")}</button>
        </form>
    `;

    toggleModal(html);
}

function createNewWishlistFour(groupContextID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    try {
        var wishlistClaimable = document.getElementById("wishlist_claimable").checked;
        var wishlistHideClaimers = document.getElementById("wishlist_hide_claimers").checked;
        var wishlistPublic = document.getElementById("wishlist_public").checked;
        wishlistObject.claimable = wishlistClaimable
        wishlistObject.hide_claimers = wishlistHideClaimers
        wishlistObject.public = wishlistPublic
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }
    
    wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))
    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createNewWishlistThree', String(groupContextID), String(userID), String(wishlistObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" class="" ${onSubmit('createWishlist', String(groupContextID), String(userID), String(wishlistObjectBase64))}>
            <label for="addToGroups" style="" class="">${t("Add the wishlist to any groups?")}</label><br>
            <div id="addToGroups">
            </div>

            <div class="alert alert-danger form-error" id="wishlist-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit" href="/">${t("Create wishlist")}</button>
        </form>
    `;

    toggleModal(html);
    getGroupsForWishlist(groupContextID, wishlistObject.groups);
}

// selectedGroups, when given, are the group IDs to tick (those chosen
// before); otherwise the group the page is about is ticked.
function getGroupsForWishlist(groupContextID, selectedGroups) {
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
                placeGroupCheckboxes(result.groups, groupContextID, selectedGroups);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/groups");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeGroupCheckboxes(groupArray, groupContextID, selectedGroups) {
    groupOfCheckboxes = document.getElementById("addToGroups");

    if(groupArray.length == 0) {
        groupOfCheckboxes.innerHTML = t("You are not a member of any groups :(")
        return;
    }
    groupArray.forEach(group => {
        var groupHTML = ""

        if(selectedGroups ? selectedGroups.includes(group.id) : (groupContextID && groupContextID == group.id)) {
            groupHTML = "checked"
        }

        html = `
            <input class="clickable" style="margin-top: 1em;" type="checkbox" id="addGroup-${group.id}" name="addGroup-${group.id}" value="confirm" ${groupHTML}>
            <label for="addGroup-${group.id}" style="margin-bottom: 1em;" class="clickable">${group.name}</label><br>
        `;
        groupOfCheckboxes.innerHTML += html;
    });
}

function createWishlist(groupContextID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    var groupsToAdd = [];
    var groupsToAddChildren = document.getElementById("addToGroups").children
    for(var i = 0; i < groupsToAddChildren.length; i++) {
        if(groupsToAddChildren[i].checked) {
            var groupIDToAdd = groupsToAddChildren[i].name.replace("addGroup-", '');
            groupsToAdd.push(groupIDToAdd);
        }
    }
    wishlistObject.groups = groupsToAdd;
    var backBase64 = toBASE64(JSON.stringify(wishlistObject));

    var form_obj = { 
        "name" : wishlistObject.name,
        "description" : wishlistObject.description,
        "date": wishlistObject.date,
        "groups": groupsToAdd,
        "claimable": wishlistObject.claimable,
        "hide_claimers": wishlistObject.hide_claimers,
        "expires": wishlistObject.expires,
        "public": wishlistObject.public
    };
    var form_data = JSON.stringify(form_obj);

    var groupContextIDString = ""
    if(groupContextID && groupContextID != "false") {
        groupContextIDString = "?groupContextID=" + groupContextID
    }

    if(!disableModalSubmit()) {
        return false;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                result = {error: "Could not reach API."};
            }

            if(result.error) {
                if(!modalIsOpen()) {
                    error(translateAPIMessage(result.error));
                } else if(isNameError(result)) {
                    // Fixed on the name step: go back to it, with what was
                    // entered, the groups ticked here included.
                    createNewWishlist(groupContextID, userID, backBase64);
                    showFormError("wishlist-form-error", translateAPIMessage(result.error));
                } else {
                    showFormError("wishlist-form-error", translateAPIMessage(result.error));
                }
            } else {
                success(translateAPIMessage(result.message));
                wishlists = result.wishlists;
                placeWishlists(wishlists, userID, groupContextID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists" + groupContextIDString);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function toggleWishListDate(wrapperID) {
    try {
        var wrapper = document.getElementById(wrapperID)

        if (wrapper.classList.contains('wishlist-date-wrapper-extended')) {
            wrapper.classList.remove('wishlist-date-wrapper-extended')
            wrapper.classList.add('wishlist-date-wrapper-minimized')
        } else if (wrapper.classList.contains('wishlist-date-wrapper-minimized')) {
            wrapper.classList.remove('wishlist-date-wrapper-minimized')
            wrapper.classList.add('wishlist-date-wrapper-extended')
        }
    } catch(e) {
        console.log("Failed to toggle wishlist date wrapper: " + e)
    }
}

function add_groups(wishlist_id, user_id) {

    var selected_members = [];
    var select_list = document.getElementById("wishlist-input-members-" + wishlist_id)

    for (var i=0; i < select_list.options.length; i++) {
        opt = select_list.options[i];
    
        if (opt.selected) {
            selected_members.push(opt.value);
        }
    }

    var form_obj = { 
        "groups": selected_members
    };

    var form_data = JSON.stringify(form_obj);

    console.log(form_data)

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
                console.log(result);

                wishlists = result.wishlists;

                console.log("Placing wishlists after member is added: ")
                showWishlistsInGroup(wishlists, user_id);
                
            }

        } else {
            info(t("Adding groups..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlist_id + "/add");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;

}

function deleteWishlist(wishlistID, userID) {
    if(!confirm(t("Are you sure you want to delete this wishlist?"))) {
        return;
    }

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
                removeWishlist(wishlistID, userID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "auth/wishlists/" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function editWishlist(userID, wishlistID){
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
                editWishlistTwo(userID, wishlistID, toBASE64(JSON.stringify(result.wishlist)))
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function editWishlistTwo(userID, wishlistID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))
    var html = '';

    html += `
        <form action="" class="" ${onSubmit('editWishlistThree', String(wishlistID), String(userID), String(wishlistObjectBase64))}>      
            <div class="title-two">${t("Edit wishlist")}</div>

            <label class="form-label" for="wishlist_name">${t("Name")}</label>
            <input type="text" name="wishlist_name" id="wishlist_name" placeholder="${t("Wishlist name")}" autocomplete="off" required value="${wishlistObject.name}" />

            <label class="form-label" for="wishlist_description">${t("Description")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <textarea name="wishlist_description" id="wishlist_description" placeholder="${t("Wishlist description")}" autocomplete="off" rows="3">${wishlistObject.description}</textarea>

            <div class="alert alert-danger form-error" id="wishlist-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit">${t("Next")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;

    toggleModal(html);
}

function editWishlistThree(wishlistID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    try {
        var wishlistName = document.getElementById("wishlist_name").value;
        var wishlistDescription = document.getElementById("wishlist_description").value;
        wishlistObject.name = wishlistName
        wishlistObject.description = wishlistDescription

        if(wishlistName.trim() === "") {
            showFormError("wishlist-form-error", t("The wishlist needs a name."));
            document.getElementById("wishlist_name").focus();
            return false;
        }
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }
    
    wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))

    if(wishlistObject.expires && wishlistObject.date) {
        try {
            var wishlist_date_object = new Date(wishlistObject.date)
            var wishlistDate = wishlist_date_object.toISOString().split('T')[0];
        } catch(e) {
            alert(t("Invalid date selected."));
            return;
        }
    } else {
        var now = new Date
        var wishlistDate = now.toISOString().split('T')[0];
    }

    var checkedHTML = ""
    var extendedHTML = "wishlist-date-wrapper-minimized"
    if(wishlistObject.expires) {
        checkedHTML = "checked"
        extendedHTML = "wishlist-date-wrapper-extended"
    }

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('editWishlistTwo', String(userID), String(wishlistID), String(wishlistObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" class="" ${onSubmit('editWishlistFour', String(wishlistID), String(userID), String(wishlistObjectBase64))}>
            <input class="clickable" data-on-click="toggleWishListDate" data-click-args="[&quot;wishlist_date_wrapper_new&quot;]" style="" type="checkbox" id="wishlist_expires" name="wishlist_expires" value="confirm" ${checkedHTML}>
            <label for="wishlist_expires" style="" class="clickable">${t("Does the wishlist expire?")}</label><br>
            
            <div id="wishlist_date_wrapper_new" class="wishlist-date-wrapper ${extendedHTML}" style="margin-top: 1em;">
                <label for="wishlist_date">${t("When does your wishlist expire?")}</label><br>
                <input type="date" name="wishlist_date" id="wishlist_date" placeholder="${t("Wishlist expiration")}" autocomplete="off" value="${wishlistDate}"/>
            </div>

            <button id="register-button" type="submit" href="/">${t("Next")}</button>
        </form>
    `;

    toggleModal(html);
}

function editWishlistFour(wishlistID, userID, wishlistObjectBase64) {
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    try {
        var wishlistExpires = document.getElementById("wishlist_expires").checked;
        var wishlistDate = document.getElementById("wishlist_date").value;
        wishlistObject.expires = wishlistExpires

        if(wishlistExpires) {
            try {
                var wishlist_date_object = new Date(wishlistDate)
                var wishlistDate = wishlist_date_object.toISOString();
            } catch(e) {
                alert(t("Invalid date selected."));
                return;
            }
        } else {
            var wishlistDate = "2006-01-02T15:04:05.000Z";
        }

        wishlistObject.date = wishlistDate
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }
    
    wishlistObjectBase64 = toBASE64(JSON.stringify(wishlistObject))

    var claimableHTML = ""
    var publicHTML = ""
    var checkedDisplay = "none"
    var hideClaimersHTML = ""
    if(wishlistObject.claimable) {
        claimableHTML = "checked"
        checkedDisplay = "flex"
    }
    if(wishlistObject.public) {
        publicHTML = "checked"
    }
    if(wishlistObject.hide_claimers) {
        hideClaimersHTML = "checked"
    }

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('editWishlistThree', String(wishlistID), String(userID), String(wishlistObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" class="" ${onSubmit('editWishlistFive', String(wishlistID), String(userID), String(wishlistObjectBase64))}>
            <input class="clickable" data-on-click="ToggleHideClaimersOption" style="" type="checkbox" id="wishlist_claimable" name="wishlist_claimable" value="confirm" ${claimableHTML}>
            <label for="wishlist_claimable" style="margin-bottom: 1em;" class="clickable">${t("Allow users to claim wishes.")}</label><br>

            <input class="clickable" style="display: ${checkedDisplay};" type="checkbox" id="wishlist_hide_claimers" name="wishlist_hide_claimers" value="confirm" ${hideClaimersHTML}>
            <label for="wishlist_hide_claimers" id="wishlist_hide_claimers_label" style="margin-bottom: 1em; display: ${checkedDisplay};" class="clickable">${t("Hide claimers from other claimers.")}</label><br>

            <input class="clickable" data-on-click="publicWishlistCheck" style="" type="checkbox" id="wishlist_public" name="wishlist_public" value="confirm" ${publicHTML}>
            <label for="wishlist_public" style="margin-bottom: 1em;" class="clickable">${t("Make this wishlist public and shareable.")}</label><br>
            
            <div class="alert alert-danger form-error" id="wishlist-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit" href="/">${t("Update wishlist")}</button>
        </form>
    `;

    toggleModal(html);
}

function editWishlistFive(wishlistID, userID, wishlistObjectBase64) {
    var wishlistClaimable = document.getElementById("wishlist_claimable").checked;
    var wishlistHideClaimers = document.getElementById("wishlist_hide_claimers").checked;
    var wishlistPublic = document.getElementById("wishlist_public").checked;
    var wishlistObject = JSON.parse(fromBASE64(wishlistObjectBase64))

    if(wishlistPublic && wishlistClaimable) {
        alert(t("A wishlist cannot have claimable wishes and be public to users without accounts."))
        return;
    }

    var form_obj = { 
        "name" : wishlistObject.name,
        "description" : wishlistObject.description,
        "date": wishlistObject.date,
        "claimable": wishlistClaimable,
        "hide_claimers": wishlistHideClaimers,
        "expires": wishlistObject.expires,
        "public": wishlistPublic
    };
    var form_data = JSON.stringify(form_obj);

    if(!confirm(t("Are you sure you want to update this wishlist?"))) {
        return;
    }

    if(!disableModalSubmit()) {
        return false;
    }

    // What was chosen on this step, kept if a refusal sends us back.
    wishlistObject.claimable = wishlistClaimable;
    wishlistObject.hide_claimers = wishlistHideClaimers;
    wishlistObject.public = wishlistPublic;
    var backBase64 = toBASE64(JSON.stringify(wishlistObject));

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                result = {error: "Could not reach API."};
            }

            if(result.error) {
                if(!modalIsOpen()) {
                    error(translateAPIMessage(result.error));
                } else if(isNameError(result)) {
                    // Fixed on the name step: go back to it, with what was
                    // entered.
                    editWishlistTwo(userID, wishlistID, backBase64);
                    showFormError("wishlist-form-error", translateAPIMessage(result.error));
                } else {
                    showFormError("wishlist-form-error", translateAPIMessage(result.error));
                }
            } else {
                success(translateAPIMessage(result.message))
                placeWishlist(result.wishlist, result.public_url);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function showGroupsInWishlist(wishlistID, userID, groupContextID){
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
                showGroupsInWishlistTwo(result.groups, userID, wishlistID, groupContextID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/groups?memberOfWishlistID=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function showGroupsInWishlistTwo(groupArray, userID, wishlistID, groupContextID) {
    var html = '<div class="group-members" id="group_' + wishlistID + '_members" style="">'
    html += '<div class="text-body">' + t("The wishlist is in these groups:") + '</div>'

    if(groupArray.length > 0) {
        for(var j = 0; j < groupArray.length; j++) {
            html += `
                <div class="group-member hoverable-opacity" title="${t("Wishlist")}">
                    <div class="group-title">
                        <div class="profile-icon" id="group_member_image_${groupArray[j].id}">
                            <img class="icon-img " src="/assets/users.svg">
                        </div>

                        <div class="group-title-text">
                            ${groupArray[j].name}
                        </div>
                    </div>

                    <div class="profile-icon clickable" ${onClick('removeWishlistFromGroup', String(wishlistID), String(groupArray[j].id), String(userID), String(groupContextID))} title="${t("Remove wishlist from group")}">
                        <img class="icon-img " src="/assets/x.svg">
                    </div>
                </div>
            `;
        }
    } else {
        html += t("None :(");
    }
    html += `
        <div id="wishlist-input" class="wishlist-input">
            <button id="register-button" ${onClick('addGroupsToWishlist', String(wishlistID), String(userID))} type="" href="/">${t("Add wishlist to group")}</button>
        </div>
    `;

    toggleModal(html);
}

function removeWishlistFromGroup(wishlistID, groupID, userID, groupContextID) {
    if(!confirm(t("Are you sure you want to remove your wishlist from this group?"))) {
        return;
    }

    var form_obj = { 
        "group_id" : groupID
    };
    var form_data = JSON.stringify(form_obj);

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
                if(groupID == groupContextID) {
                    removeWishlist(wishlistID, userID)
                    toggleModal(false);
                } else {
                    showGroupsInWishlist(wishlistID, userID);
                }
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID + "/remove");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function addGroupsToWishlist(wishlistID, userID) {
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
                addGroupsToWishlistTwo(result.groups, userID, wishlistID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/groups?notAMemberOfWishlistID=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function addGroupsToWishlistTwo(groupArray, userID, wishlistID) {
    var groupListHTML = '<datalist id="userList">'
    var groupListIDHTML = '<datalist id="userIDList">'
    for (let index = 0; index < groupArray.length; index++) {
        const displayName = groupArray[index].name;
        const id = groupArray[index].id

        groupListHTML += `<option value="${displayName}">${displayName}</option>`
        groupListIDHTML += `<option value="${id}">${displayName}</option>`
    }
    groupListHTML += '</datalist>'
    groupListIDHTML += '</datalist>'

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('showGroupsInWishlist', String(wishlistID), String(userID))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberID" style="">${t("Add the wishlist to groups:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberID" id="newMemberID" list="userList" placeholder="${t("My cool group")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;" />
            <div class="profile-icon clickable" data-on-click="addGroupToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${groupListHTML}
        ${groupListIDHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('addGroupsToWishlistThree', String(wishlistID), String(userID))}>
            <button id="register-button" type="submit" href="/">${t("Add to group")}</button>
        </form>
    `;

    toggleModal(html);
}

function addGroupToSelection() {
    var newMemberName = document.getElementById("newMemberID").value
    var newMemberID = ""
    if(!newMemberName || newMemberName == "") {
        return;
    }

    var membersDatalistDiv = document.getElementById("userIDList")
    for (let index = 0; index < membersDatalistDiv.children.length; index++) {
        if(membersDatalistDiv.children[index].innerHTML == newMemberName) {
            newMemberID = membersDatalistDiv.children[index].value
            membersDatalistDiv.removeChild(membersDatalistDiv.children[index])
        }
    }

    if(!newMemberID || newMemberID == "") {
        alert(t("Invalid group"))
        return;
    }

    var membersDatalistDiv = document.getElementById("userList")
    for (let index = 0; index < membersDatalistDiv.children.length; index++) {
        if(membersDatalistDiv.children[index].value == newMemberName) {
            membersDatalistDiv.removeChild(membersDatalistDiv.children[index])
        }
    }

    var membersDiv = document.getElementById("newMembers")
    var membersDivChildren = membersDiv.children

    for (let index = 0; index < membersDivChildren.length; index++) {
        var child = membersDivChildren[index]
        var childString = child.innerText
        if(childString.includes(newMemberName)) {
            return;
        }
    }

    var html = `
        <div class="group-member hoverable-opacity" title="${t("Group")}" id="newMember-${newMemberID}">
            <input type="hidden" id="newMember-value" value="${newMemberID}">
            <input type="hidden" id="newMember-name" value="${newMemberName}">

            <div class="group-title">
                <div class="profile-icon icon-border icon-background" id="group_member_image_wrapper_${newMemberID}">
                    <img class="icon-img " src="/assets/users.svg" id="group_member_image_${newMemberID}">
                </div>

                <div class="group-title-text">
                    ${newMemberName}
                </div>
            </div>

            <div class="profile-icon clickable" ${onClick('removeUserFromSelection', String(newMemberID))} title="${t("Remove group")}">
                <img class="icon-img " src="/assets/x.svg">
            </div>
        </div>
    `;

    membersDiv.innerHTML += html
    document.getElementById("newMemberID").value = ""
}

function addGroupsToWishlistThree(wishlistID, userID) {
    var selectedGroups = [];
    var newMembersDivChildren = document.getElementById("newMembers").children

    if(newMembersDivChildren.length == 0) {
        alert(t("No groups added :("));
        return;
    }

    for (var i=0; i < newMembersDivChildren.length; i++) {
        var newMemberID = newMembersDivChildren[i].id.replace("newMember-", "")
        selectedGroups.push(newMemberID)
    }

    var form_obj = { 
        "groups": selectedGroups
    };

    var form_data = JSON.stringify(form_obj);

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
                showGroupsInWishlist(wishlistID, userID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID + "/join");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function showWishlistCollaboratorsInWishlist(wishlistID, userID){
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
                showWishlistCollaboratorsInWishlistTwo(result.wishlist, userID, wishlistID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function showWishlistCollaboratorsInWishlistTwo(wishlistObject, userID, wishlistID) {
    var html = '<div class="group-members" id="group_' + wishlistID + '_members" style="">'
    html += '<div class="text-body">' + t("Collaborators in this wishlist:") + '</div>'
    var ownerID = wishlistObject.owner.id;

    if(wishlistObject.collaborators.length > 0) {
        for(var j = 0; j < wishlistObject.collaborators.length; j++) {
            html += '<div class="group-member hoverable-opacity" title="' + t("Group member") + '">'

            html += '<div class="group-title">';

                html += `<div class="profile-icon icon-border icon-background" id="group_member_image_${wishlistObject.collaborators[j].user.id}_${wishlistID}">`
                html += '<img class="icon-img " src="/assets/user.svg">'
                html += '</div>'

                html += `
                    <div class="group-title-text">
                        ${wishlistObject.collaborators[j].user.first_name} ${wishlistObject.collaborators[j].user.last_name}
                    </div>
                `;

            html += '</div>'

            if(ownerID == userID && wishlistObject.collaborators[j].id !== userID) {
                var collaboratorName = wishlistObject.collaborators[j].user.first_name + " " + wishlistObject.collaborators[j].user.last_name;
                html += `<div class="profile-icon clickable" ${onClick('removeWishlistCollaborator', String(wishlistID), String(wishlistObject.collaborators[j].user.id), String(userID), collaboratorName)} title="${t("Remove collaborator")}">`
                html += '<img class="icon-img " src="/assets/x.svg">'
                html += '</div>'
            }

            html += '</div>'
        }
    } else {
        html += t("None :(")
    }
    html += "</div>"

    if(ownerID == userID) {
        html += '<div id="wishlist-input" class="wishlist-input">';
        html += `<button id="register-button" ${onClick('addWishlistCollaborator', String(wishlistID), String(userID))} type="" href="/">${t("Add collaborators")}</button>`;
        html += '</div>';
    }

    toggleModal(html);

    for(var j = 0; j < wishlistObject.collaborators.length; j++) {
        getGroupMemberProfileImage(wishlistObject.collaborators[j].user.id, `group_member_image_${wishlistObject.collaborators[j].user.id}_${wishlistID}`)
    }
}

// Asks before removing a collaborator, and whether the wishlist's owner takes
// over the wishes they added to it (they can also do that later, wish by
// wish).
function removeWishlistCollaborator(wishlistID, collaboratorUserID, userID, collaboratorName) {
    var html = `
        <div class="top-left-button">
            <button type="button" class="profile-icon clickable icon-button" ${onClick('showWishlistCollaboratorsInWishlist', String(wishlistID), String(userID))} title="${t("Go back")}" aria-label="${t("Go back")}">
                <img class="icon-img " src="/assets/arrow-left.svg" alt="">
            </button>
        </div>

        <form action="" ${onSubmit('removeWishlistCollaboratorTwo', String(wishlistID), String(collaboratorUserID), String(userID))}>
            <p class="text-body">${escapeHTML(t("Remove {name} from the collaborators of your wishlist?", {name: collaboratorName}))}</p>
            <div class="take-over-option">
                <input type="checkbox" id="take-over-wishes" name="take-over-wishes" checked>
                <label for="take-over-wishes">${t("Take over the wishes they added to this wishlist")}</label>
            </div>
            <p class="text-body take-over-help">${t("You become their owner. A wish that is also on a wishlist you don't manage, such as one of theirs, is copied onto yours instead. You can also take a wish over later, from your wishlist.")}</p>

            <div class="alert alert-danger form-error" id="remove-collaborator-error" role="alert" style="display: none;"></div>

            <button id="remove-collaborator-submit" type="submit">${t("Remove collaborator")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;
    toggleModal(html);
    return false;
}

function removeWishlistCollaboratorTwo(wishlistID, collaboratorUserID, userID) {
    var submit = document.getElementById("remove-collaborator-submit");
    if(submit.disabled) {
        return false;
    }
    submit.disabled = true;
    hideFormError("remove-collaborator-error");

    var form_obj = {
        "user_id" : collaboratorUserID,
        "take_over_wishes" : document.getElementById("take-over-wishes").checked
    };
    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showFormError("remove-collaborator-error", t("Could not reach API."));
                return;
            }
            
            if(result.error) {
                showFormError("remove-collaborator-error", translateAPIMessage(result.error));
            } else {
                showWishlistCollaboratorsInWishlist(wishlistID, userID);
                // The collaborator is removed even when some of their wishes
                // couldn't be taken over; the message says so.
                if(result.took_over_all === false) {
                    error(translateAPIMessage(result.message));
                }
                // On the wishlist's own page, its wishes may have changed hands.
                if(typeof get_wishes === "function" && typeof wishlist_id !== "undefined" && typeof group_id !== "undefined" && wishlist_id == wishlistID) {
                    get_wishes(wishlistID, group_id, userID, true);
                }
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID + "/un-collaborate");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function addWishlistCollaborator(wishlistID, userID){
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
                addWishlistCollaboratorTwo(result.users, wishlistID, userID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users?notACollaboratorOfWishlistID=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function addWishlistCollaboratorTwo(usersArray, wishlistID, userID) {
    usersArray = addUniqueDisplayNames(usersArray)

    var userListHTML = '<datalist id="userList">'
    var userListIDHTML = '<datalist id="userIDList">'
    for (let index = 0; index < usersArray.length; index++) {
        if(usersArray[index].id == userID) {
            continue
        }

        const displayName = usersArray[index].displayName;
        const id = usersArray[index].id

        userListHTML += `<option value="${displayName}">${displayName}</option>`
        userListIDHTML += `<option value="${id}">${displayName}</option>`
    }
    userListHTML += '</datalist>'
    userListIDHTML += '</datalist>'

    var html = `
        <div class="profile-icon clickable top-left-button" ${onClick('showWishlistCollaboratorsInWishlist', String(wishlistID), String(userID))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberMail" style="">${t("Add collaborators:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberMail" id="newMemberMail" list="userList" placeholder="${t("Ola Nordmann")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;"/>
            <div class="profile-icon clickable" data-on-click="addUserToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${userListHTML}
        ${userListIDHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('addWishlistCollaboratorThree', String(wishlistID), String(userID))}>   
            <button id="register-button" type="submit" href="/">${t("Save")}</button>
        </form>
    `;

    toggleModal(html);
}

function addWishlistCollaboratorThree(wishlistID, userID) {
    var selectedMembers = [];
    var newMembersDivChildren = document.getElementById("newMembers").children

    if(newMembersDivChildren.length == 0) {
        alert(t("No members added :("));
        return;
    }

    for (var i=0; i < newMembersDivChildren.length; i++) {
        var newMemberID = newMembersDivChildren[i].id.replace("newMember-", "")
        selectedMembers.push(newMemberID)
    }

    var form_obj = { 
        "users": selectedMembers
    };
    var form_data = JSON.stringify(form_obj);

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
                showWishlistCollaboratorsInWishlist(wishlistID, userID)
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID + "/collaborate");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function ToggleHideClaimersOption() {
    try {
        allowClaiming = document.getElementById('wishlist_claimable').checked
        hideClaimers = document.getElementById('wishlist_hide_claimers')
        hideClaimersLabel = document.getElementById('wishlist_hide_claimers_label')
        if(allowClaiming) {
            hideClaimers.style.display = "flex"
            hideClaimersLabel.style.display = "flex"
            document.getElementById("wishlist_public").checked = false;
        } else {
            hideClaimers.style.display = "none"
            hideClaimersLabel.style.display = "none"
        }
    } catch (error) {
        console.log("Failed to toggle hide claimers section. Error: " + error)
    }
}

function publicWishlistCheck() {
    try {
        var public = document.getElementById("wishlist_public").checked;
        if(public) {
            document.getElementById("wishlist_claimable").checked = false;
            ToggleHideClaimersOption();
        }
    } catch (error) {
        console.log("Failed to validate public wishlist conditions.")
    }
}

// Asks whom to hand the wishlist to: one of its collaborators or someone in
// the owner's groups. The server refuses someone who isn't in every group it
// is shared with.
function transferWishlist(wishlistID, userID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                var result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }

            if(result.error) {
                error(translateAPIMessage(result.error));
                return;
            }

            var users = result.users.filter(function(user) {
                return user.id != userID;
            });
            if(users.length == 0) {
                toggleModal(`
                    <form action="">
                        <div class="title-two">${t("Transfer wishlist")}</div>
                        <p class="form-hint">${t("There's nobody to transfer it to. You can transfer a wishlist to a collaborator on it or to someone in one of your groups.")}</p>
                        <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
                    </form>
                `);
                return;
            }

            var options = '<option value="" selected disabled>' + t("Choose someone") + '</option>';
            users.sort(function(a, b) {
                return (a.first_name + " " + a.last_name).localeCompare(b.first_name + " " + b.last_name);
            });
            for(var i = 0; i < users.length; i++) {
                options += `<option value="${escapeHTML(users[i].id)}">${escapeHTML(users[i].first_name + " " + users[i].last_name)}</option>`;
            }

            var html = `
                <form action="" ${onSubmit('transferWishlistTwo', String(wishlistID), String(userID))}>
                    <div class="title-two">${t("Transfer wishlist")}</div>

                    <label class="form-label" for="transfer-wishlist-user">${t("New owner")}</label>
                    <select id="transfer-wishlist-user" name="transfer-wishlist-user" required>${options}</select>
                    <p class="form-hint">${t("They become its owner, and you stay on as a collaborator; the wishes you added stay yours. They must be in every one of your groups the wishlist is shared with.")}</p>

                    <div class="alert alert-danger form-error" id="transfer-form-error" role="alert" style="display: none;"></div>

                    <button id="transfer-form-submit" type="submit">${t("Transfer wishlist")}</button>
                    <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
                </form>
            `;
            toggleModal(html);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlistID + "/transfer-candidates");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Shows why the transfer failed inside the form, which stays open.
function showTransferError(message) {
    var errorBox = document.getElementById("transfer-form-error");
    errorBox.textContent = message;
    errorBox.style.display = "block";
    document.getElementById("transfer-form-submit").disabled = false;
}

function transferWishlistTwo(wishlistID, userID) {
    var submit = document.getElementById("transfer-form-submit");
    if(submit.disabled) {
        return false;
    }
    document.getElementById("transfer-form-error").style.display = "none";

    var select = document.getElementById("transfer-wishlist-user");
    var newOwnerName = select.options[select.selectedIndex].text;
    if(!confirm(t("Transfer this wishlist to {name}? You will no longer be its owner.", {name: newOwnerName}))) {
        return false;
    }
    submit.disabled = true;

    var form_data = JSON.stringify({ "user_id": select.value });

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                var result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showTransferError(t("Could not reach API."));
                return;
            }

            if(result.error) {
                showTransferError(translateAPIMessage(result.error));
            } else {
                // You are a collaborator now: the page shows the list as one.
                window.location.reload();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishlists/" + wishlistID + "/transfer");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    createNewWishlist,
    createNewWishlistTwo,
    createNewWishlistThree,
    createNewWishlistFour,
    createWishlist,
    toggleWishListDate,
    deleteWishlist,
    editWishlist,
    editWishlistTwo,
    editWishlistThree,
    editWishlistFour,
    editWishlistFive,
    showGroupsInWishlist,
    removeWishlistFromGroup,
    addGroupsToWishlist,
    addGroupToSelection,
    addGroupsToWishlistThree,
    showWishlistCollaboratorsInWishlist,
    removeWishlistCollaborator,
    removeWishlistCollaboratorTwo,
    transferWishlist,
    transferWishlistTwo,
    addWishlistCollaborator,
    addWishlistCollaboratorThree,
    ToggleHideClaimersOption,
    publicWishlistCheck,
});
