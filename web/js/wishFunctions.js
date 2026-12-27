function openURLModal(url) {
    var html = '';

    html += `
        <form action="" class="" ${onSubmit('openURLModalTwo', url)}>
            <label for="" style="margin-top: 0.5em;">${t("Are you sure you want to open this link?")}</label><br>

            <div class="urlWrapper unselectable">
                ${escapeHTML(url)}
            </div>
            
            <button id="go-button" type="submit" href="/">${t("Go")}</button>
        </form>
    `;

    toggleModal(html);
}

function openURLModalTwo(url) {
    openExternalURL(url)
    toggleModal(false)
}

// A wish on several wishlists can be taken off this one, or, by someone who
// may change it on all of them, deleted from every one.
function deleteWish(wishID, wishlistID, groupID, userID, wishlistCount, editableEverywhere) {
    if(wishlistCount > 1) {
        var html = `
            <label style="margin-top: 0.5em;">${tPlural(wishlistCount, "This wish is on {count} wishlist.", "This wish is on {count} wishlists.")}</label><br>
            <button type="button" ${onClick('removeWishFromWishlist', String(wishID), String(wishlistID), String(userID))}>${t("Remove from this wishlist")}</button>
        `;
        if(editableEverywhere) {
            html += `<button type="button" ${onClick('deleteWishEverywhere', String(wishID), String(wishlistID), String(userID), true)}>${tPlural(wishlistCount, "Delete from its {count} wishlist", "Delete from all {count} wishlists")}</button>`;
        } else {
            html += `<p class="text-body">${t("It is also on wishlists you can't change, so you can only remove it from this one.")}</p>`;
        }
        toggleModal(html);
        return false;
    }

    deleteWishEverywhere(wishID, wishlistID, userID, false);
    return false;
}

function deleteWishEverywhere(wishID, wishlistID, userID, confirmed) {
    if(!confirmed && !confirm(t("Are you sure you want to delete this wish?"))) {
        return;
    }
    if(confirmed && !confirm(t("Are you sure you want to delete this wish from every wishlist it is on?"))) {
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
                toggleModal(false);
                placeWishes(result.wishes, wishlistID, userID);
                refreshCategories(wishlistID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "auth/wishes/" + wishID + "?wishlist=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function removeWishFromWishlist(wishID, wishlistID, userID) {
    if(!confirm(t("Are you sure you want to remove this wish from this wishlist? It stays on the others."))) {
        return;
    }
    changeWishWishlist(wishID, wishlistID, wishlistID, userID, false, function(result) {
        success(translateAPIMessage(result.message));
    });
}

// The "show on wishlists" picker: the wishlists the wish's owner owns or
// collaborates on that the user may change, ticked where the wish is on them.
function manageWishWishlists(wishID, wishlistID, userID) {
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
                placeWishWishlists(result, wishID, wishlistID, userID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishes/" + wishID + "/wishlists");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeWishWishlists(result, wishID, wishlistID, userID) {
    var placedCount = result.hidden_wishlists;
    for(var i = 0; i < result.wishlists.length; i++) {
        if(result.wishlists[i].placed) {
            placedCount++;
        }
    }

    var html = '<label style="margin-top: 0.5em;">' + t("Show this wish on:") + '</label><br>';
    html += '<div class="wish-wishlists-picker">';
    var groups = wishlistsByOwner(result.wishlists, userID);
    for(var g = 0; g < groups.length; g++) {
        html += wishlistGroupTitle(groups, g);
        for(var i = 0; i < groups[g].wishlists.length; i++) {
            var wishlist = groups[g].wishlists[i];
            var checkboxID = 'wish-wishlist-' + wishlist.id;
            var checked = wishlist.placed ? ' checked' : '';
            var disabled = wishlist.can_edit ? '' : ' disabled';
            var title = wishlist.can_edit ? (wishlist.expired ? ' title="' + t("This wishlist has expired.") + '"' : '') : ' title="' + t("You can't change this wishlist.") + '"';
            html += `<div class="wish-wishlists-picker-row${wishlist.expired ? ' wish-wishlists-picker-expired' : ''}"${title}>`;
            html += `<input class="clickable" type="checkbox" id="${checkboxID}"${checked}${disabled} ${onChange('toggleWishWishlist', String(wishID), String(wishlist.id), String(wishlistID), String(userID), wishlist.placed, placedCount)}>`;
            html += `<label for="${checkboxID}" class="clickable">${wishlistPickerName(wishlist)}</label>`;
            html += '</div>';
        }
    }
    html += '</div>';

    if(result.hidden_wishlists > 0) {
        html += `<p class="text-body">${tPlural(result.hidden_wishlists, "It is also on {count} wishlist you can't see.", "It is also on {count} wishlists you can't see.")}</p>`;
    }

    html += '<p class="text-body">' + t("A claim on the wish holds on every wishlist it is on. Its category is set per wishlist.") + '</p>';

    toggleModal(html);
}

function toggleWishWishlist(wishID, targetWishlistID, currentWishlistID, userID, placed, placedCount) {
    if(placed && placedCount <= 1) {
        if(!confirm(t("This is the only wishlist the wish is on, so removing it deletes the wish. Continue?"))) {
            manageWishWishlists(wishID, currentWishlistID, userID);
            return;
        }
    }

    // While the picker stays open, the ticked box is the answer: a status
    // message would close it and scroll the page to the top.
    changeWishWishlist(wishID, targetWishlistID, currentWishlistID, userID, !placed, function(result) {
        if(!result.wish_deleted && result.wishlists.length > 0) {
            placeWishWishlists(result, wishID, currentWishlistID, userID);
        } else {
            success(translateAPIMessage(result.message));
        }
    });
}

// The pickers' wishlists in groups by owner: the user's own first, then each
// other owner's shared lists, live ones before expired ones in each.
function wishlistsByOwner(wishlists, userID) {
    var groups = [];
    var byOwner = {};
    for(var i = 0; i < wishlists.length; i++) {
        var wishlist = wishlists[i];
        var ownerID = wishlist.owner_id || '';
        if(!byOwner[ownerID]) {
            byOwner[ownerID] = {
                own: ownerID == userID,
                title: ownerID == userID ? t("Your wishlists") : (wishlist.owner_name ? t("{name}'s wishlists", {name: isolate(wishlist.owner_name)}) : t("Someone's wishlists")),
                wishlists: []
            };
            groups.push(byOwner[ownerID]);
        }
        byOwner[ownerID].wishlists.push(wishlist);
    }
    groups.sort(function(a, b) {
        if(a.own != b.own) {
            return a.own ? -1 : 1;
        }
        return a.title.localeCompare(b.title);
    });
    for(var g = 0; g < groups.length; g++) {
        groups[g].wishlists = liveWishlistsFirst(groups[g].wishlists);
    }
    return groups;
}

// A heading over a group of wishlists, when there is more than one group.
function wishlistGroupTitle(groups, index) {
    if(groups.length < 2) {
        return '';
    }
    return '<div class="wish-wishlists-picker-group">' + escapeHTML(groups[index].title) + '</div>';
}

// Live wishlists first, then expired ones, each group in the order given.
function liveWishlistsFirst(wishlists) {
    var live = [];
    var expired = [];
    for(var i = 0; i < wishlists.length; i++) {
        (wishlists[i].expired ? expired : live).push(wishlists[i]);
    }
    return live.concat(expired);
}

function wishlistPickerName(wishlist) {
    var html = userText(wishlist.name);
    if(wishlist.expired) {
        html += ' <span class="wish-wishlists-picker-note">' + t("(expired)") + '</span>';
    }
    return html;
}

// Puts a wish on, or takes it off, a wishlist, then reloads the wishes shown.
// onDone says how it went, so it can keep a modal open without a status
// message.
function changeWishWishlist(wishID, targetWishlistID, currentWishlistID, userID, add, onDone) {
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
                manageWishWishlists(wishID, currentWishlistID, userID);
            } else {
                onDone(result);
                get_wishes(currentWishlistID, group_id, userID);
                refreshCategories(currentWishlistID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(add ? "post" : "delete", api_url + "auth/wishes/" + wishID + "/wishlists/" + targetWishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function editWish(wishID, wishlistID, groupID, userID) {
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
                showEditWishForm(wishID, wishlistID, userID, result.wish);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishes/" + wishID + "?wishlist=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Creating and editing a wish share one single-screen form: every field is on
// it at once, so nothing has to be carried between steps, and a save the server
// refuses leaves the form open with what was typed. A wish's name, note, link,
// price, quantity and image show on every wishlist it is on, so when the user
// can't change it on all of them (locked) only its category stays editable.
function wishFormFieldsHTML(wishObject, currency, selectedCategoryID, locked) {
    var price = (typeof wishObject.price === "number" && !isNaN(wishObject.price)) ? wishObject.price : "";
    var readonly = locked ? ' readonly' : '';

    return `
        <label class="form-label" for="wish_name">${t("Name")}</label>
        <input type="text" name="wish_name" id="wish_name" placeholder="${t("Wish name")}" autocomplete="off" value="${escapeHTML(wishObject.name)}" required${readonly} ${onInput('updateWishQuantityPreview')} />

        <label class="form-label" for="wish_url">${t("Link")} <span class="form-label-optional">${t("(optional)")}</span></label>
        <input type="text" name="wish_url" id="wish_url" placeholder="${t("Wish URL")}" inputmode="url" autocomplete="off" value="${escapeHTML(wishObject.url)}"${readonly} />

        <label class="form-label" for="wish_price">${t("Price")} <span class="form-label-optional">${t("(optional)")}</span></label>
        <input type="number" name="wish_price" id="wish_price" step="0.01" min="0" inputmode="decimal" placeholder="${t("Wish price in {currency}", {currency: escapeHTML(currency)})}" value="${price}" autocomplete="off"${readonly} />

        ${wishQuantityFieldHTML(wishObject, readonly)}

        <label class="form-label" for="wish_note">${t("Note")} <span class="form-label-optional">${t("(optional)")}</span></label>
        <textarea name="wish_note" id="wish_note" placeholder="${t("Wish note")}" autocomplete="off" rows="3"${readonly}>${escapeHTML(wishObject.note)}</textarea>

        ${categoryPickerHTML(selectedCategoryID)}
    `;
}

function wishFormButtonsHTML(submitText) {
    return `
        <div class="alert alert-danger form-error" id="wish-form-error" role="alert" style="display: none;"></div>

        <button id="wish-form-submit" type="submit">${submitText}</button>
        <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
    `;
}

// The "how many" field of the wish form. The wish's name describes one of
// what is wanted, so the preview under it spells out what claimers can buy.
function wishQuantityFieldHTML(wishObject, readonly) {
    var quantity = wishObject.quantity ? wishObject.quantity : 1;
    return `
        <label class="form-label" for="wish_quantity">${t("How many do you want?")}</label>
        <input type="number" name="wish_quantity" id="wish_quantity" min="1" max="99" step="1" inputmode="numeric" value="${quantity}" autocomplete="off" required${readonly} ${onInput('updateWishQuantityPreview')} />
        <p class="text-body wish-quantity-preview" id="wish-quantity-preview"></p>
    `;
}

function updateWishQuantityPreview() {
    var preview = document.getElementById("wish-quantity-preview");
    var nameInput = document.getElementById("wish_name");
    if(!preview || !nameInput) {
        return;
    }
    var quantity = readWishQuantity();
    if(quantity > 1) {
        preview.textContent = tPlural(quantity, "Others can buy up to {count} × “{name}”, so the name should describe one of them.", "Others can buy up to {count} × “{name}”, so the name should describe one of them.", {name: isolate(nameInput.value.trim())});
    } else {
        preview.textContent = "";
    }
}

function readWishQuantity() {
    var input = document.getElementById("wish_quantity");
    var quantity = input ? parseInt(input.value, 10) : 1;
    return isNaN(quantity) ? 1 : quantity;
}

function sharedFieldsLocked(wishObject) {
    return wishObject.editable_everywhere === false;
}

function sharedFieldsLockedNotice(wishObject) {
    if(!sharedFieldsLocked(wishObject)) {
        return '';
    }
    return '<p class="text-body">' + t("This wish is also on wishlists you can't change, so you can only change its category here.") + '</p>';
}

function createWish(wishlistID, userID, currency) {
    var wishObject = { "name": "", "note": "", "url": "", "price": null, "quantity": 1 };

    var html = `
        <form action="" ${onSubmit('submitCreateWish', String(wishlistID), String(userID))}>
            <div class="title-two">${t("Create wish")}</div>

            ${wishFormFieldsHTML(wishObject, currency, "", false)}

            <div id="wish-also-on" class="full-width"></div>

            <label class="form-label" for="wish_image">${t("Image")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <input type="file" name="wish_image" id="wish_image" accept="image/png, image/jpeg" />

            ${wishFormButtonsHTML(t("Create wish"))}
        </form>
    `;

    toggleModal(html);
    document.getElementById("wish_name").focus();
    placeAlsoOnPicker(wishlistID, userID, []);
}

// The "also show on" checklist of a new wish: the other wishlists the user,
// who will own it, owns or collaborates on. It loads after the form, and
// stays empty when there are none.
function placeAlsoOnPicker(wishlistID, userID, selectedIDs) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                return;
            }

            var wrapper = document.getElementById("wish-also-on");
            if(result.error || !wrapper) {
                return;
            }

            var html = '';
            var others = [];
            for(var i = 0; i < result.wishlists.length; i++) {
                if(result.wishlists[i].id != wishlistID && result.wishlists[i].can_edit) {
                    others.push(result.wishlists[i]);
                }
            }
            var groups = wishlistsByOwner(others, userID);
            for(var g = 0; g < groups.length; g++) {
                html += wishlistGroupTitle(groups, g);
                for(var i = 0; i < groups[g].wishlists.length; i++) {
                    var wishlist = groups[g].wishlists[i];
                    var checkboxID = 'wish-also-on-' + wishlist.id;
                    var checked = selectedIDs.indexOf(wishlist.id) >= 0 ? ' checked' : '';
                    var title = wishlist.expired ? ' title="' + t("This wishlist has expired.") + '"' : '';
                    html += `<div class="wish-wishlists-picker-row${wishlist.expired ? ' wish-wishlists-picker-expired' : ''}"${title}>`;
                    html += `<input class="clickable wish-also-on-checkbox" type="checkbox" id="${checkboxID}" value="${wishlist.id}"${checked}>`;
                    html += `<label for="${checkboxID}" class="clickable">${wishlistPickerName(wishlist)}</label>`;
                    html += '</div>';
                }
            }

            if(html != '') {
                wrapper.innerHTML = '<div class="form-label">' + t("Also show on") + ' <span class="form-label-optional">' + t("(optional)") + '</span></div><div class="wish-wishlists-picker">' + html + '</div>';
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlistID + "/placement-options");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// The wishlists ticked in the "also show on" checklist; none when it hasn't
// loaded.
function readAlsoOnSelection() {
    var ids = [];
    var checkboxes = document.querySelectorAll(".wish-also-on-checkbox");
    for(var i = 0; i < checkboxes.length; i++) {
        if(checkboxes[i].checked) {
            ids.push(checkboxes[i].value);
        }
    }
    return ids;
}

function showEditWishForm(wishID, wishlistID, userID, wishObject) {
    var selectedCategoryID = wishObject.category_id ? wishObject.category_id : (wishObject.category ? wishObject.category.id : "");
    var locked = sharedFieldsLocked(wishObject);

    // A wish without an image just offers the upload; one with an image picks
    // between keeping, replacing and removing it. The image shows on every
    // wishlist too, so a locked wish offers neither.
    var imageHTML = '';
    if(locked) {
        imageHTML = '';
    } else if(wishObject.image) {
        imageHTML = `
            <div class="form-label" id="wish-image-label">${t("Image")}</div>
            <div class="wish-image-edit">
                <img id="modal-img" class="wish-image-edit-img" src="/assets/loading.gif" alt="${t("Current image of the wish")}">
            </div>

            <div class="button-grouping" id="image-button-grouping" role="group" aria-labelledby="wish-image-label">
                <button type="button" id="button-grouping-part-leave" class="button-grouping-part button-grouping-part-border button-grouping-part-selected" aria-pressed="true" data-on-click="toggleEditWishImage" data-click-args="[&quot;leave&quot;]">${t("Keep")}</button>
                <button type="button" id="button-grouping-part-replace" class="button-grouping-part button-grouping-part-border" aria-pressed="false" data-on-click="toggleEditWishImage" data-click-args="[&quot;replace&quot;]">${t("Replace")}</button>
                <button type="button" id="button-grouping-part-delete" class="button-grouping-part" aria-pressed="false" data-on-click="toggleEditWishImage" data-click-args="[&quot;delete&quot;]">${t("Remove")}</button>
            </div>

            <div class="full-width" id="edit-wish-replace-image" style="display: none;">
                <label class="form-label" for="wish_image">${t("New image")}</label>
                <input type="file" name="wish_image" id="wish_image" accept="image/png, image/jpeg" />
            </div>
        `;
    } else {
        imageHTML = `
            <label class="form-label" for="wish_image">${t("Image")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <input type="file" name="wish_image" id="wish_image" accept="image/png, image/jpeg" />
        `;
    }

    var html = `
        <form action="" ${onSubmit('submitEditWish', String(wishID), String(wishlistID), String(userID))}>
            <div class="title-two">${t("Edit wish")}</div>

            ${sharedFieldsLockedNotice(wishObject)}

            ${wishFormFieldsHTML(wishObject, wishObject.currency, selectedCategoryID, locked)}

            ${imageHTML}

            <input type="hidden" id="image_delete" value="false">

            ${wishFormButtonsHTML(t("Save wish"))}
        </form>
    `;

    toggleModal(html);
    updateWishQuantityPreview();
    document.getElementById(locked ? "wish_category" : "wish_name").focus();

    if(!locked && wishObject.image) {
        GetWishImage(wishID);
    }
}

function toggleEditWishImage(buttonName) {
    var choices = ['leave', 'replace', 'delete'];
    if(choices.indexOf(buttonName) === -1) {
        console.log('No button case hit. Input: ' + buttonName)
        return;
    }

    var replacing = buttonName == 'replace';
    document.getElementById('edit-wish-replace-image').style.display = replacing ? 'block' : 'none';
    document.getElementById('image_delete').value = buttonName == 'delete' ? 'true' : 'false';
    document.getElementById('wish_image').required = replacing;
    if(!replacing) {
        document.getElementById('wish_image').value = "";
    }

    choices.forEach(function(choice) {
        var button = document.getElementById('button-grouping-part-' + choice);
        button.classList.toggle('button-grouping-part-selected', choice == buttonName);
        button.setAttribute('aria-pressed', choice == buttonName ? 'true' : 'false');
    });
}

function showWishFormError(message) {
    var errorBox = document.getElementById("wish-form-error");
    if(!errorBox) {
        error(message);
        return;
    }
    errorBox.textContent = message;
    errorBox.style.display = "block";
    errorBox.scrollIntoView({ block: "nearest" });
}

// The submit button stays disabled while a save is in flight, so a double tap
// can't create the same wish twice.
function setWishFormBusy(busy) {
    var button = document.getElementById("wish-form-submit");
    if(button) {
        button.disabled = busy;
    }
}

// Reads the shared fields, or returns null when they can't be saved (showing
// why) or a save is already under way.
function readWishForm() {
    if(document.getElementById("wish-form-submit").disabled) {
        return null;
    }

    var errorBox = document.getElementById("wish-form-error");
    errorBox.style.display = "none";

    var wishObject = {
        "name": document.getElementById("wish_name").value,
        "note": document.getElementById("wish_note").value,
        "url": document.getElementById("wish_url").value,
        "price": parseFloat(document.getElementById("wish_price").value),
        "quantity": readWishQuantity(),
        "category_id": null,
        "category_name": ""
    };
    readCategorySelection(wishObject);

    if(wishObject.name.trim().length < 5) {
        showWishFormError(t("The name of the wish must be five or more letters."));
        document.getElementById("wish_name").focus();
        return null;
    }

    return wishObject;
}

// Calls back with the chosen image as a data URL, or "" when none was picked
// (or the form has no image field, as for a locked wish).
function readWishImage(callback) {
    var imageInput = document.getElementById('wish_image');
    var wishImage = imageInput ? imageInput.files[0] : undefined;

    if(!wishImage) {
        callback("");
        return;
    }

    if(wishImage.size > 10000000) {
        showWishFormError(t("Image exceeds 10MB size limit."));
        setWishFormBusy(false);
        return;
    }

    get_base64(wishImage).then(callback, function() {
        showWishFormError(t("Could not read the image."));
        setWishFormBusy(false);
    });
}

function submitCreateWish(wishlistID, userID) {
    var wishObject = readWishForm();
    if(!wishObject) {
        return;
    }
    var alsoWishlistIDs = readAlsoOnSelection();

    setWishFormBusy(true);
    readWishImage(function(imageData) {
        var form_obj = {
            "name" : wishObject.name,
            "note" : wishObject.note,
            "url": wishObject.url,
            "price": wishObject.price,
            "quantity": wishObject.quantity,
            "image_data": imageData,
            "category_id": wishObject.category_id ? wishObject.category_id : null,
            "category_name": wishObject.category_name ? wishObject.category_name : "",
            "also_wishlist_ids": alsoWishlistIDs
        };

        sendWishForm(api_url + "auth/wishes?wishlist=" + wishlistID, JSON.stringify(form_obj), wishlistID, userID);
    });
}

function submitEditWish(wishID, wishlistID, userID) {
    var wishObject = readWishForm();
    if(!wishObject) {
        return;
    }

    var imageDelete = document.getElementById('image_delete').value == 'true';
    if(imageDelete && !confirm(t("Remove the image from this wish?"))) {
        return;
    }

    setWishFormBusy(true);
    readWishImage(function(imageData) {
        var form_obj = {
            "name" : wishObject.name,
            "note" : wishObject.note,
            "url": wishObject.url,
            "price": wishObject.price,
            "image_data": imageData,
            "image_delete": imageDelete,
            "category_id": wishObject.category_id ? wishObject.category_id : null,
            "category_name": wishObject.category_name ? wishObject.category_name : ""
        };
        // Left out unless it was changed here: some of the wish may have been
        // received since the form was opened.
        var quantityInput = document.getElementById("wish_quantity");
        if(quantityInput && quantityInput.value !== quantityInput.defaultValue) {
            form_obj.quantity = wishObject.quantity;
        }

        sendWishForm(api_url + "auth/wishes/" + wishID + "?wishlist=" + wishlistID, JSON.stringify(form_obj), wishlistID, userID);
    });
}

function sendWishForm(url, form_data, wishlistID, userID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showWishFormError(t("Could not reach API."));
                setWishFormBusy(false);
                return;
            }

            if(result.error) {
                showWishFormError(translateAPIMessage(result.error));
                setWishFormBusy(false);
            } else {
                // Re-render the full list so the wish lands under its (possibly
                // changed) category, and refresh the picker's category cache.
                placeWishes(result.wishes, wishlistID, userID);
                refreshCategories(wishlistID);
                toggleModal(false);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", url);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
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

// Who is on a claim, and how to say so. Shared by the wishlist page and the
// "My claims" page.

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
// without a comma before "and". Each name keeps its own direction.
function joinNames(names) {
    names = names.map(isolate);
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

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openURLModal,
    openURLModalTwo,
    deleteWish,
    deleteWishEverywhere,
    removeWishFromWishlist,
    manageWishWishlists,
    toggleWishWishlist,
    editWish,
    toggleEditWishImage,
    submitEditWish,
    createWish,
    submitCreateWish,
    updateWishQuantityPreview,
});
