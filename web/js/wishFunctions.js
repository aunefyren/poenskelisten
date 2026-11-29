function openURLModal(url) {
    var html = '';

    html += `
        <form action="" class="" ${onSubmit('openURLModalTwo', url)}>
            <label for="" style="margin-top: 0.5em;">Are you sure you want to open this link?</label><br>

            <div class="urlWrapper unselectable">
                ${escapeHTML(url)}
            </div>
            
            <button id="go-button" type="submit" href="/">Go</button>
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
            <label style="margin-top: 0.5em;">This wish is on ${wishlistCount} wishlists.</label><br>
            <button type="button" ${onClick('removeWishFromWishlist', String(wishID), String(wishlistID), String(userID))}>Remove from this wishlist</button>
        `;
        if(editableEverywhere) {
            html += `<button type="button" ${onClick('deleteWishEverywhere', String(wishID), String(wishlistID), String(userID), true)}>Delete from all ${wishlistCount} wishlists</button>`;
        } else {
            html += `<p class="text-body">It is also on wishlists you can't change, so you can only remove it from this one.</p>`;
        }
        toggleModal(html);
        return false;
    }

    deleteWishEverywhere(wishID, wishlistID, userID, false);
    return false;
}

function deleteWishEverywhere(wishID, wishlistID, userID, confirmed) {
    if(!confirmed && !confirm("Are you sure you want to delete this wish?")) {
        return;
    }
    if(confirmed && !confirm("Are you sure you want to delete this wish from every wishlist it is on?")) {
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {
                error(result.error);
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
    if(!confirm("Are you sure you want to remove this wish from this wishlist? It stays on the others.")) {
        return;
    }
    changeWishWishlist(wishID, wishlistID, wishlistID, userID, false, function(result) {
        success(result.message);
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
                error("Could not reach API.");
                return;
            }

            if(result.error) {
                error(result.error);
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

    var html = '<label style="margin-top: 0.5em;">Show this wish on:</label><br>';
    html += '<div class="wish-wishlists-picker">';
    var groups = wishlistsByOwner(result.wishlists, userID);
    for(var g = 0; g < groups.length; g++) {
        html += wishlistGroupTitle(groups, g);
        for(var i = 0; i < groups[g].wishlists.length; i++) {
            var wishlist = groups[g].wishlists[i];
            var checkboxID = 'wish-wishlist-' + wishlist.id;
            var checked = wishlist.placed ? ' checked' : '';
            var disabled = wishlist.can_edit ? '' : ' disabled';
            var title = wishlist.can_edit ? (wishlist.expired ? ' title="This wishlist has expired."' : '') : ' title="You can\'t change this wishlist."';
            html += `<div class="wish-wishlists-picker-row${wishlist.expired ? ' wish-wishlists-picker-expired' : ''}"${title}>`;
            html += `<input class="clickable" type="checkbox" id="${checkboxID}"${checked}${disabled} ${onChange('toggleWishWishlist', String(wishID), String(wishlist.id), String(wishlistID), String(userID), wishlist.placed, placedCount)}>`;
            html += `<label for="${checkboxID}" class="clickable">${wishlistPickerName(wishlist)}</label>`;
            html += '</div>';
        }
    }
    html += '</div>';

    if(result.hidden_wishlists > 0) {
        html += `<p class="text-body">It is also on ${result.hidden_wishlists} ${result.hidden_wishlists == 1 ? "wishlist" : "wishlists"} you can't see.</p>`;
    }

    html += '<p class="text-body">A claim on the wish holds on every wishlist it is on. Its category is set per wishlist.</p>';

    toggleModal(html);
}

function toggleWishWishlist(wishID, targetWishlistID, currentWishlistID, userID, placed, placedCount) {
    if(placed && placedCount <= 1) {
        if(!confirm("This is the only wishlist the wish is on, so removing it deletes the wish. Continue?")) {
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
            success(result.message);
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
                title: ownerID == userID ? "Your wishlists" : (wishlist.owner_name || "Someone") + "'s wishlists",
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
    var html = escapeHTML(wishlist.name);
    if(wishlist.expired) {
        html += ' <span class="wish-wishlists-picker-note">(expired)</span>';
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
                error("Could not reach API.");
                return;
            }

            if(result.error) {
                error(result.error);
                manageWishWishlists(wishID, currentWishlistID, userID);
            } else {
                onDone(result);
                get_wishes(currentWishlistID, group_id, userID, true);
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
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {
                error(result.error);
            } else {
                editWishTwo(wishID, wishlistID, groupID, userID, toBASE64(JSON.stringify(result.wish)));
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

function editWishTwo(wishID, wishlistID, groupID, userID, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))
    wishObject.image_delete = false;
    
    var html = '';
    var readonly = sharedFieldsLocked(wishObject) ? ' readonly' : '';

    html += `
        <form action="" ${onSubmit('editWishThree', String(wishID), String(wishlistID), String(groupID), String(userID), String(wishObjectBase64))}>
            <label for="wish_name">Edit wish:</label><br>
            ${sharedFieldsLockedNotice(wishObject)}
            <input type="text" name="wish_name" id="wish_name" placeholder="Wish name" value="${wishObject.name}" autocomplete="off" required${readonly} />
            <button id="register-button" type="submit" href="/">Next</button>
        </form>
    `;

    toggleModal(html);
}

function editWishThree(wishID, wishlistID, groupID, userID, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))

    try {
        var wishName = document.getElementById("wish_name").value

        if(wishName == "" || wishName.length < 5) {
            alert("Wish name too short");
            return
        }

        wishObject.name = wishName
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    wishObjectBase64 = toBASE64(JSON.stringify(wishObject))

    var selectedCategoryID = wishObject.category_id ? wishObject.category_id : (wishObject.category ? wishObject.category.id : "");
    var readonly = sharedFieldsLocked(wishObject) ? ' readonly' : '';

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('editWishTwo', String(wishID), String(wishlistID), String(groupID), String(userID), String(wishObjectBase64))} title="Go back" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" ${onSubmit('editWishFour', String(wishID), String(wishlistID), String(groupID), String(userID), String(wishObjectBase64))}>
            <label for="wish_note" style="">Optional details:</label><br>

            <textarea name="wish_note" id="wish_note" placeholder="Wish note" value="" autocomplete="off" rows="3"${readonly} />${escapeHTML(wishObject.note)}</textarea>

            <input type="text" name="wish_url" id="wish_url" placeholder="Wish URL" value="${escapeHTML(wishObject.url)}" autocomplete="off"${readonly} />

            <input type="number" name="wish_price" id="wish_price" step="0.01" min="0" placeholder="Wish price in ${wishObject.currency}" value="${wishObject.price}" autocomplete="off"${readonly} />

            ${wishQuantityFieldHTML(wishObject, readonly)}

            ${categoryPickerHTML(selectedCategoryID)}

            <button id="register-button" type="submit" href="/">Next</button>
        </form>
    `;

    toggleModal(html);
    updateWishQuantityPreview(wishObject.name);
}

function editWishFour(wishID, wishlistID, groupID, userID, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))

    try {
        var wishNote = document.getElementById("wish_note").value
        var wishURL = document.getElementById("wish_url").value
        var wishPrice = parseFloat(document.getElementById("wish_price").value)
        wishObject.note = wishNote
        wishObject.url = wishURL
        wishObject.price = wishPrice
        wishObject.quantity = readWishQuantity()
        readCategorySelection(wishObject)
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    wishObjectBase64 = toBASE64(JSON.stringify(wishObject))

    // The image shows on every wishlist too, so there is nothing more to
    // change here.
    if(sharedFieldsLocked(wishObject)) {
        editWishFive(wishID, userID, wishlistID, groupID, wishObjectBase64);
        return;
    }

    var imageHTML = '';
    var deleteButtonHTML = 'clickable button-grouping-part';
    var deleteButtonInputHTML = 'delete'
    if(wishObject.image) {
        imageHTML += `
            <div class="wish-image-edit">
                <img id="modal-img" class="wish-image-edit-img" src="/assets/loading.gif">
            </div>
        `
    } else {
        deleteButtonHTML = 'button-grouping-part-disabled unselectable'
        deleteButtonInputHTML = ''
    }

    var html = '';
    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('editWishThree', String(wishID), String(wishlistID), String(groupID), String(userID), String(wishObjectBase64))} title="Go back" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <div id="wishlists-title" class="title-two" style="margin-bottom: 0.25em;">
            Image:
        </div>

        <form action="" ${onSubmit('editWishFive', String(wishID), String(userID), String(wishlistID), String(groupID), String(wishObjectBase64))}>
            ${imageHTML}

            <div class="button-grouping" id="image-button-grouping">
                <div id="button-grouping-part-leave" class="clickable button-grouping-part button-grouping-part-border button-grouping-part-selected" data-on-click="toggleEditWishImage" data-click-args="[&quot;leave&quot;]">Leave</div>
                <div id="button-grouping-part-replace" class="clickable button-grouping-part button-grouping-part-border" data-on-click="toggleEditWishImage" data-click-args="[&quot;replace&quot;]">Replace</div>
                <div id="button-grouping-part-delete" class="${deleteButtonHTML}" ${onClick('toggleEditWishImage', String(deleteButtonInputHTML))}>Delete</div>
            </div>

            <div class="form-input-wrapper" id="edit-wish-replace-image" style="display: none;">
                <label id="form-input-icon" for="wish_image" style="">Replace optional image:</label>
                <input type="file" name="wish_image" id="wish_image" placeholder="" value="" accept="image/png, image/jpeg" />
            </div>

            <input type="hidden" id="image_delete" value="false">
            
            <button id="register-button" type="submit" href="/">Save wish</button>
        </form>
    `;

    toggleModal(html);

    if(wishObject.image) {
        GetWishImage(wishID);
    }
}

// The "how many" field of the wish form. The wish's name describes one of
// what is wanted, so the preview under it spells out what claimers can buy.
function wishQuantityFieldHTML(wishObject, readonly) {
    var quantity = wishObject.quantity ? wishObject.quantity : 1;
    return `
        <label for="wish_quantity" style="margin-top: 0.5em;">How many of this do you want?</label>
        <input type="number" name="wish_quantity" id="wish_quantity" min="1" max="99" step="1" value="${quantity}" autocomplete="off" required${readonly} ${onInput('updateWishQuantityPreview', String(wishObject.name))} />
        <p class="text-body wish-quantity-preview" id="wish-quantity-preview"></p>
    `;
}

function updateWishQuantityPreview(wishName) {
    var preview = document.getElementById("wish-quantity-preview");
    if(!preview) {
        return;
    }
    var quantity = readWishQuantity();
    if(quantity > 1) {
        preview.textContent = "Others can buy up to " + quantity + " \u00d7 \u201c" + wishName + "\u201d, so the name should describe one of them.";
    } else {
        preview.textContent = "";
    }
}

function readWishQuantity() {
    var input = document.getElementById("wish_quantity");
    var quantity = input ? parseInt(input.value, 10) : 1;
    return isNaN(quantity) ? 1 : quantity;
}

// A wish's name, note, link, price, quantity and image show on every
// wishlist it is on, so someone who can't change it on all of them can only
// set its category on this one.
function sharedFieldsLocked(wishObject) {
    return wishObject.editable_everywhere === false;
}

function sharedFieldsLockedNotice(wishObject) {
    if(!sharedFieldsLocked(wishObject)) {
        return '';
    }
    return '<p class="text-body">This wish is also on wishlists you can\'t change, so you can only change its category here.</p>';
}

function toggleEditWishImage(buttonName) {
    switch(buttonName) {
        case 'replace':
            formElement = document.getElementById('edit-wish-replace-image')
            formDisplay = formElement.style.display

            if(formDisplay == 'none') {
                formElement.style.display = 'flex'
            } else {
                formElement.style.display = 'none'
            }
            document.getElementById('image_delete').value = 'false'
            document.getElementById('wish_image').required = true

            document.getElementById('button-grouping-part-leave').classList.remove('button-grouping-part-selected')
            document.getElementById('button-grouping-part-replace').classList.add('button-grouping-part-selected')
            document.getElementById('button-grouping-part-delete').classList.remove('button-grouping-part-selected')
            break;
        case 'delete':
            document.getElementById('edit-wish-replace-image').style.display = 'none'
            document.getElementById('image_delete').value = 'true'
            document.getElementById('wish_image').value = ""
            document.getElementById('wish_image').required = false

            document.getElementById('button-grouping-part-leave').classList.remove('button-grouping-part-selected')
            document.getElementById('button-grouping-part-replace').classList.remove('button-grouping-part-selected')
            document.getElementById('button-grouping-part-delete').classList.add('button-grouping-part-selected')
            break;
        case 'leave':
            document.getElementById('edit-wish-replace-image').style.display = 'none'
            document.getElementById('image_delete').value = 'false'
            document.getElementById('wish_image').value = ""
            document.getElementById('wish_image').required = false

            document.getElementById('button-grouping-part-leave').classList.add('button-grouping-part-selected')
            document.getElementById('button-grouping-part-replace').classList.remove('button-grouping-part-selected')
            document.getElementById('button-grouping-part-delete').classList.remove('button-grouping-part-selected')
            break;
        default:
            console.log('No button case hit. Input: ' + buttonName)
    }
    

    

}

function editWishFive(wishID, userID, wishlistID, groupID, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))

    if(!confirm("Are you sure you want to update this wish?")) {
        return;
    }

    var imageInput = document.getElementById('wish_image');
    var imageDeleteInput = document.getElementById('image_delete');
    var wish_image = imageInput ? imageInput.files[0] : undefined;
    var imageDeleteString = imageDeleteInput ? imageDeleteInput.value : 'false';
    var imageDelete = false

    if(imageDeleteString == 'true') {
        imageDelete = true;
    }

    if(wish_image) {
        if(wish_image.size > 10000000) {
            error("Image exceeds 10MB size limit.")
            return;
        }

        wish_image = get_base64(wish_image);
        
        wish_image.then(function(result) {
            var form_obj = {
                "name" : wishObject.name,
                "note" : wishObject.note,
                "url": wishObject.url,
                "price": wishObject.price,
                "quantity": wishObject.quantity ? wishObject.quantity : 1,
                "image_data": result,
                "image_delete": imageDelete,
                "category_id": wishObject.category_id ? wishObject.category_id : null,
                "category_name": wishObject.category_name ? wishObject.category_name : ""
            };

            var form_data = JSON.stringify(form_obj);

            editWishSix(form_data, wishID, userID, wishlistID, groupID);
        });
    } else {
        var form_obj = {
            "name" : wishObject.name,
            "note" : wishObject.note,
            "url": wishObject.url,
            "price": wishObject.price,
            "quantity": wishObject.quantity ? wishObject.quantity : 1,
            "image_data": "",
            "image_delete": imageDelete,
            "category_id": wishObject.category_id ? wishObject.category_id : null,
            "category_name": wishObject.category_name ? wishObject.category_name : ""
        };

        var form_data = JSON.stringify(form_obj);
        editWishSix(form_data, wishID, userID, wishlistID, groupID)
    }

}

function editWishSix(form_data, wishID, userID, wishlistID, groupID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {
                error(result.error);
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
    xhttp.open("post", api_url + "auth/wishes/" + wishID + "?wishlist=" + wishlistID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function createWish(wishlistID, userID, currency, wishObjectBase64) {
    try {
        var wishObject = JSON.parse(fromBASE64(wishObjectBase64))
    } catch (error) {
        var wishObject = {
            "name": "",
            "note" : "",
            "image": "",
            "url": "",
            "price": null,
            "quantity": 1,
            "category_id": null,
            "category_name": "",
            "also_wishlist_ids": []
        }
        wishObjectBase64 = toBASE64(JSON.stringify(wishObject))
        console.log("Remade object. Error: " + error)
    }

    var html = '';
    
    html += `
        <form action="" ${onSubmit('createWishTwo', String(wishlistID), String(userID), String(currency), String(wishObjectBase64))}>        
            <label for="wish_name">Create wish:</label><br>
            <input type="text" name="wish_name" id="wish_name" placeholder="Wish name" autocomplete="off" value="${wishObject.name}" required />

            <button id="register-button" type="submit" href="/">Next</button>
        </form>
    `;

    toggleModal(html);
}

function createWishTwo(wishlistID, userID, currency, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))

    try {
        var wishName = document.getElementById("wish_name").value
        wishObject.name = wishName

        if(wishName == "" || wishName.length < 5) {
            alert("Wish name too short");
            return
        }
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    wishObjectBase64 = toBASE64(JSON.stringify(wishObject))

    var selectedCategoryID = wishObject.category_id ? wishObject.category_id : "";

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createWish', String(wishlistID), String(userID), String(currency), String(wishObjectBase64))} title="Go back" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" ${onSubmit('createWishThree', String(wishlistID), String(userID), String(wishObjectBase64))}>
            <label for="wish_note" style="">Optional details:</label><br>

            <textarea name="wish_note" id="wish_note" placeholder="Wish note" autocomplete="off" rows="3" />${escapeHTML(wishObject.note)}</textarea>

            <input type="text" name="wish_url" id="wish_url" placeholder="Wish URL" autocomplete="off" value="${escapeHTML(wishObject.url)}" />

            <input type="number" name="wish_price" id="wish_price" step="0.01" min="0" placeholder="Wish price in ${currency}" value="${wishObject.price}" autocomplete="off" />

            ${wishQuantityFieldHTML(wishObject, '')}

            ${categoryPickerHTML(selectedCategoryID)}

            <div id="wish-also-on"></div>

            <button id="register-button" type="submit" href="/">Next</button>
        </form>
    `;

    toggleModal(html);
    updateWishQuantityPreview(wishObject.name);
    placeAlsoOnPicker(wishlistID, userID, wishObject.also_wishlist_ids || []);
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
                    var title = wishlist.expired ? ' title="This wishlist has expired."' : '';
                    html += `<div class="wish-wishlists-picker-row${wishlist.expired ? ' wish-wishlists-picker-expired' : ''}"${title}>`;
                    html += `<input class="clickable wish-also-on-checkbox" type="checkbox" id="${checkboxID}" value="${wishlist.id}"${checked}>`;
                    html += `<label for="${checkboxID}" class="clickable">${wishlistPickerName(wishlist)}</label>`;
                    html += '</div>';
                }
            }

            if(html != '') {
                wrapper.innerHTML = '<label style="margin-top: 0.5em;">Also show on (optional):</label><br><div class="wish-wishlists-picker">' + html + '</div>';
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlistID + "/placement-options");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// Reads the "also show on" checklist into the wish object, unless it hasn't
// loaded, in which case the earlier choice stands.
function readAlsoOnSelection(wishObject) {
    var checkboxes = document.querySelectorAll(".wish-also-on-checkbox");
    if(checkboxes.length == 0) {
        return;
    }
    wishObject.also_wishlist_ids = [];
    for(var i = 0; i < checkboxes.length; i++) {
        if(checkboxes[i].checked) {
            wishObject.also_wishlist_ids.push(checkboxes[i].value);
        }
    }
}

function createWishThree(wishlistID, userID, wishObjectBase64) {
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))

    try {
        var wishNote = document.getElementById("wish_note").value
        var wishURL = document.getElementById("wish_url").value
        var wishPrice = parseFloat(document.getElementById("wish_price").value)
        wishObject.note = wishNote
        wishObject.url = wishURL
        wishObject.price = wishPrice
        wishObject.quantity = readWishQuantity()
        readCategorySelection(wishObject)
        readAlsoOnSelection(wishObject)
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    wishObjectBase64 = toBASE64(JSON.stringify(wishObject))
    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createWishTwo', String(wishlistID), String(userID), String(currency), String(wishObjectBase64))} title="Go back" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <form action="" ${onSubmit('createWishFour', String(wishlistID), String(userID), String(wishObjectBase64))}>
            <label id="form-input-icon" for="wish_image" style="">Add optional image:</label>
            <input type="file" name="wish_image" id="wish_image" placeholder="" value="${wishObject.image}" accept="image/png, image/jpeg" />
            
            <button id="register-button" type="submit" href="/">Create wish</button>
        </form>
    `;

    toggleModal(html);
}

function createWishFour(wishlistID, userID, wishObjectBase64){
    var wishObject = JSON.parse(fromBASE64(wishObjectBase64))
    var wish_image = document.getElementById('wish_image').files[0];

    if(wish_image) {
        if(wish_image.size > 10000000) {
            error("Image exceeds 10MB size limit.")
            return;
        }

        wish_image = get_base64(wish_image);
        
        wish_image.then(function(result) {
            var form_obj = {
                "name" : wishObject.name,
                "note" : wishObject.note,
                "url": wishObject.url,
                "price": wishObject.price,
                "quantity": wishObject.quantity ? wishObject.quantity : 1,
                "image_data": result,
                "category_id": wishObject.category_id ? wishObject.category_id : null,
                "category_name": wishObject.category_name ? wishObject.category_name : "",
                "also_wishlist_ids": wishObject.also_wishlist_ids ? wishObject.also_wishlist_ids : []
            };

            var form_data = JSON.stringify(form_obj);

            createWishFive(form_data, wishlistID, userID);
        });

    } else {
        var form_obj = {
                "name" : wishObject.name,
                "note" : wishObject.note,
                "url": wishObject.url,
                "price": wishObject.price,
                "quantity": wishObject.quantity ? wishObject.quantity : 1,
                "image_data": "",
                "category_id": wishObject.category_id ? wishObject.category_id : null,
                "category_name": wishObject.category_name ? wishObject.category_name : "",
                "also_wishlist_ids": wishObject.also_wishlist_ids ? wishObject.also_wishlist_ids : []
            };

        var form_data = JSON.stringify(form_obj);

        createWishFive(form_data, wishlistID, userID);
    }
}

function createWishFive(form_data, wishlistID, userID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {
                error(result.error);
            } else {
                placeWishes(result.wishes, wishlistID, userID);
                refreshCategories(wishlistID);
                toggleModal(false);
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishes?wishlist=" + wishlistID);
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
                error("Could not reach API.");

                // Disable modal
                document.getElementById("myModal").style.display = "none";

                return;
            }
    
            if(result.error) {
                error(result.error);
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
    editWishTwo,
    editWishThree,
    editWishFour,
    toggleEditWishImage,
    editWishFive,
    createWish,
    createWishTwo,
    createWishThree,
    createWishFour,
    updateWishQuantityPreview,
});
