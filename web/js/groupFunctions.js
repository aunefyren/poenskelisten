function editGroup(user_id, group_id){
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
                editGroupTwo(user_id, group_id, result.group)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/groups/" + group_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function editGroupTwo(user_id, group_id, groupObject) {
    var html = '';

    html += `
        <form action="" class="" ${onSubmit('updateGroup', String(group_id), String(user_id), String(groupObject.name))}>
                                
            <div class="title-two">${t("Edit group")}</div>

            <label class="form-label" for="group_name">${t("Name")}</label>
            <input type="text" name="group_name" id="group_name" placeholder="${t("Group name")}" value="${escapeHTML(groupObject.name)}" autocomplete="off" required />
            
            <label class="form-label" for="group_description">${t("Description")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <textarea name="group_description" id="group_description" placeholder="${t("Group description")}" autocomplete="off">${escapeHTML(groupObject.description)}</textarea>

            <div class="alert alert-danger form-error" id="group-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit">${t("Save group")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>

        </form>
    `;

    toggleModal(html);
}

// savedName is the group's stored name, which the server takes back unchecked
// even if it's shorter than it would accept now.
function updateGroup(group_id, user_id, savedName) {
    var submit = document.getElementById("register-button");
    if(submit.disabled) {
        return false;
    }
    hideFormError("group-form-error");

    var group_title = document.getElementById("group_name").value;
    var group_description = document.getElementById("group_description").value;

    if(group_title.trim() !== savedName && nameTooShort(group_title)) {
        showFormError("group-form-error", t("The name of the group must be five or more letters."));
        document.getElementById("group_name").focus();
        return false;
    }

    var form_obj = { 
        "name" : group_title,
        "description" : group_description
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showFormError("group-form-error", t("Could not reach API."));
                return;
            }

            if(result.error) {
                showFormError("group-form-error", translateAPIMessage(result.error));
            } else {
                toggleModal();
                success(translateAPIMessage(result.message));
                placeGroup(result.group, true);
            }
        }
    };
    submit.disabled = true;
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups/" + group_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function groupMembers(groupID, userID){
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
                groupMembersTwo(result.group, userID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/groups/" + groupID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function groupMembersTwo(groupObject, userID) {
    var html = '<div class="group-members" id="group_' + groupObject.id + '_members" style="">'
    html += '<div class="text-body">' + t("Members in this group:") + '</div>'
    var ownerID = groupObject.owner.id;

    for(var j = 0; j < groupObject.members.length; j++) {
        html += '<div class="group-member hoverable-opacity" title="' + t("Group member") + '">'

        html += '<div class="group-title">';

        html += `<div class="profile-icon icon-border icon-background" id="group_member_image_${groupObject.members[j].id}_${groupObject.id}">`
        html += '<img class="icon-img " src="/assets/user.svg">'
        html += '</div>'

        html += `
            <div class="group-title-text">
                ${escapeHTML(groupObject.members[j].first_name + " " + groupObject.members[j].last_name)}
            </div>
        `;

        html += '</div>'

        if(ownerID == userID && groupObject.members[j].id !== userID) {
            html += `<div class="profile-icon clickable" ${onClick('removeGroupMember', String(groupObject.id), String(groupObject.members[j].id), String(userID))} title="${t("Remove member")}">`
            html += '<img class="icon-img " src="/assets/x.svg">'
            html += '</div>'
        } else if(groupObject.members[j].id == userID && ownerID !== userID){
            html += `<div class="profile-icon clickable" ${onClick('leaveGroup', String(groupObject.id), String(userID))} title="${t("Leave group")}">`;
            html += '<img class="icon-img " src="/assets/log-out.svg">'
            html += '</div>'
        } else if(groupObject.members[j].id == ownerID) {
            html += '<div class="profile-icon" title="' + t("Group owner") + '">'
            html += '<img class="icon-img " src="/assets/star.svg">'
            html += '</div>'
        }

        html += '</div>'
    }
    html += "</div>"

    if(ownerID == userID) {
        html += '<div id="wishlist-input" class="wishlist-input">';
        html += `<button id="register-button" ${onClick('getUsersForGroupMembers', String(groupObject.id), String(userID))} type="" href="/">${t("Add members")}</button>`;
        html += '</div>';
    }

    toggleModal(html);

    for(var j = 0; j < groupObject.members.length; j++) {
        getGroupMemberProfileImage(groupObject.members[j].id, `group_member_image_${groupObject.members[j].id}_${groupObject.id}`)
    }
}

function getUsersForGroupMembers(groupID, userID){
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
                getUsersForGroupMembersTwo(result.users, groupID, userID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users?notAMemberOfGroupID=" + groupID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function getUsersForGroupMembersTwo(usersArray, groupID, userID) {
    usersArray = addUniqueDisplayNames(usersArray)

    var pickerHTML = pickerDatalistsHTML(usersArray
        .filter(user => user.id != userID)
        .map(user => ({id: user.id, name: user.displayName})));

    var html = `
        <div class="profile-icon clickable top-left-button" ${onClick('groupMembers', String(groupID), String(userID))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberMail" style="">${t("Add members:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberMail" id="newMemberMail" list="userList" placeholder="${t("Ola Nordmann")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;" />
            <div class="profile-icon clickable" data-on-click="addUserToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${pickerHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('addGroupMembers', String(groupID), String(userID))}>   
            <button id="register-button" type="submit" href="/">${t("Save")}</button>
        </form>
    `;

    toggleModal(html);
}

function addGroupMembers(groupID, userID) {
    var selectedMembers = [];
    var newMembersDivChildren = document.getElementById("newMembers").children

    if(newMembersDivChildren.length == 0) {
        alert(t("No members added :("));
        return;
    }

    for (var i=0; i < newMembersDivChildren.length; i++) {
        var newMemberMail = newMembersDivChildren[i].id.replace("newMember-", "")
        selectedMembers.push(newMemberMail)
    }

    var form_obj = { 
        "members": selectedMembers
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
                groupMembers(groupID, userID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups/" + groupID + "/join");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function removeGroupMember(group_id, member_id, user_id) {
    if(!confirm(t("Are you sure you want to remove this member?"))) {
        return;
    }

    var form_obj = { 
        "member_id" : member_id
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
                groupMembers(group_id, user_id);
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups/" + group_id + "/remove");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function leaveGroup(group_id, user_id) {
    if(!confirm(t("Are you sure you want to leave this group?"))) {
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
                window.location.href = "/groups";
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups/" + group_id + "/leave");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function deleteGroup(group_id, user_id) {
    if(!confirm(t("Are you sure you want to delete this group?"))) {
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
                removeGroup(group_id, user_id);
            }
        } else {
            info(t("Deleting group..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "auth/groups/" + group_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function createGroup(userID, groupObjectBase64) {
    var html = '';

    try {
        var groupObject = JSON.parse(fromBASE64(groupObjectBase64))
    } catch (error) {
        var groupObject = {
            "name": "",
            "description" : "",
            "members": [],
            "wishlists": []
        }
        groupObjectBase64 = toBASE64(JSON.stringify(groupObject))
    }

    html += `
        <form action="" class="" ${onSubmit('createGroupTwo', String(userID), String(groupObjectBase64))}>  
            <div class="title-two">${t("Create group")}</div>

            <label class="form-label" for="group_name">${t("Name")}</label>
            <input type="text" name="group_name" id="group_name" placeholder="${t("Group name")}" autocomplete="off" value="${escapeHTML(groupObject.name)}" required />
            
            <label class="form-label" for="group_description">${t("Description")} <span class="form-label-optional">${t("(optional)")}</span></label>
            <textarea name="group_description" id="group_description" placeholder="${t("Group description")}" autocomplete="off">${escapeHTML(groupObject.description)}</textarea>

            <div id="newMembers" class="newMembers">
            </div>

            <div class="alert alert-danger form-error" id="group-form-error" role="alert" style="display: none;"></div>

            <button id="register-button" type="submit">${t("Next")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;

    toggleModal(html);
}

function createGroupTwo(userID, groupObjectBase64){
    var submit = document.getElementById("register-button");
    if(submit && submit.disabled) {
        return false;
    }
    hideFormError("group-form-error");

    var groupObject = JSON.parse(fromBASE64(groupObjectBase64))

    try {
        var groupName = document.getElementById("group_name").value;
        var groupDescription = document.getElementById("group_description").value;
        groupObject.name = groupName
        groupObject.description = groupDescription

        if(nameTooShort(groupName)) {
            showFormError("group-form-error", t("The name of the group must be five or more letters."));
            document.getElementById("group_name").focus();
            return
        }
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    groupObjectBase64 = toBASE64(JSON.stringify(groupObject))

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showFormError("group-form-error", t("Could not reach API."));
                return;
            }

            if(result.error) {
                showFormError("group-form-error", translateAPIMessage(result.error));
            } else {
                createGroupThree(result.users, userID, groupObjectBase64)
            }
        }
    };
    if(submit) {
        submit.disabled = true;
    }
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function createGroupThree(usersArray, userID, groupObjectBase64) {
    var groupObject = JSON.parse(fromBASE64(groupObjectBase64))
    usersArray = addUniqueDisplayNames(usersArray)

    var pickerHTML = pickerDatalistsHTML(usersArray
        .filter(user => user.id != userID)
        .map(user => ({id: user.id, name: user.displayName})));

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createGroup', String(userID), String(groupObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberMail" style="">${t("Add group members:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberMail" id="newMemberMail" list="userList" placeholder="${t("Ola Nordmann")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;" />
            <div class="profile-icon clickable" data-on-click="addUserToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${pickerHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('createGroupFour', String(userID), String(groupObjectBase64))}>
            <button id="register-button" type="submit" href="/">${t("Next")}</button>
        </form>
    `;

    toggleModal(html);
    
    try {
        groupObject.members.forEach(memberID => {
            document.getElementById("newMemberMail").value = pickerNameForID(memberID)
            addUserToSelection()
        });
    } catch (error) {
        console.log("Failed to add values. Error: " + error)
    }
}

function createGroupFour(userID, groupObjectBase64){
    var groupObject = JSON.parse(fromBASE64(groupObjectBase64))

    try {
        var newMembersDivChildren = document.getElementById("newMembers").children
        var selectedMembers = [];

        for (var i=0; i < newMembersDivChildren.length; i++) {
            var newMemberMail = newMembersDivChildren[i].id.replace("newMember-", "")
            selectedMembers.push(newMemberMail)
        }

        groupObject.members = selectedMembers
    } catch (error) {
        console.log("Failed to get values. Error: " + error)
    }

    groupObjectBase64 = toBASE64(JSON.stringify(groupObject))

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
                createGroupFive(result.wishlists, userID, groupObjectBase64)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function createGroupFive(wishlistArray, userID, groupObjectBase64) {
    var pickerHTML = pickerDatalistsHTML(wishlistArray.map(entry => ({id: entry.id, name: entry.name})));

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('createGroupTwo', String(userID), String(groupObjectBase64))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberID" style="">${t("Add your wishlists to your new group:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberID" id="newMemberID" list="userList" placeholder="${t("My cool wishlist")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;" />
            <div class="profile-icon clickable" data-on-click="addWishlistToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${pickerHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('createGroupSix', String(userID), String(groupObjectBase64))}>
            <div class="alert alert-danger form-error" id="group-form-error" role="alert" style="display: none;"></div>
            <button id="register-button" type="submit" href="/">${t("Create group")}</button>
        </form>
    `;

    toggleModal(html);

    // Wishlists chosen before, when coming back to this step.
    var groupObject = {};
    try {
        groupObject = JSON.parse(fromBASE64(groupObjectBase64));
    } catch (e) {}
    (groupObject.wishlists || []).forEach(wishlistID => {
        var name = pickerNameForID(wishlistID);
        if(name) {
            document.getElementById("newMemberID").value = name;
            addWishlistToSelection();
        }
    });
}


function createGroupSix(userID, groupObjectBase64) {
    var groupObject = JSON.parse(fromBASE64(groupObjectBase64))

    var newMembersDivChildren = document.getElementById("newMembers").children
    var selectedWishlists = [];

    for (var i=0; i < newMembersDivChildren.length; i++) {
        var newMemberMail = newMembersDivChildren[i].id.replace("newMember-", "")
        selectedWishlists.push(newMemberMail)
    }
    groupObject.wishlists = selectedWishlists

    var form_obj = { 
        "name" : groupObject.name,
        "description" : groupObject.description,
        "members": groupObject.members,
        "wishlists": selectedWishlists
    };
    var form_data = JSON.stringify(form_obj);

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
                    // entered.
                    createGroup(userID, toBASE64(JSON.stringify(groupObject)));
                    showFormError("group-form-error", translateAPIMessage(result.error));
                } else {
                    showFormError("group-form-error", translateAPIMessage(result.error));
                }
            } else {
                success(translateAPIMessage(result.message));
                groups = result.groups;
                placeGroups(groups, userID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function addWishlistToSelection() {
    addPickedEntryToSelection("newMemberID", {
        icon: "list.svg",
        iconClass: "icon-background",
        title: t("Wishlist"),
        removeTitle: t("Remove wishlist"),
        invalid: t("Invalid wishlist"),
    });
}

function showWishlistsInGroup(groupID, userID){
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
                showWishlistsInGroupTwo(result.wishlists, userID, groupID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists?owned=true&group=" + groupID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function showWishlistsInGroupTwo(wishlistArray, userID, groupID) {
    var html = '<div class="group-members" id="group_' + groupID + '_members" style="">'
    html += '<div class="text-body">' + t("The wishlists present in this group:") + '</div>'

    if(wishlistArray.length > 0) {
        for(var j = 0; j < wishlistArray.length; j++) {
            html += `
                <div class="group-member hoverable-opacity" title="${t("Wishlist")}">
                    <div class="group-title">
                        <div class="profile-icon" id="group_member_image_${wishlistArray[j].id}">
                            <img class="icon-img " src="/assets/list.svg">
                        </div>

                        <div class="group-title-text">
                            ${escapeHTML(wishlistArray[j].name)}
                        </div>
                    </div>
                    <div class="profile-icon clickable" ${onClick('removeWishlistFromGroup', String(wishlistArray[j].id), String(groupID), String(userID))} title="${t("Remove wishlist from group")}">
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
            <button id="register-button" ${onClick('addWishlistToGroup', String(groupID), String(userID))} type="" href="/">${t("Add wishlist to group")}</button>
        </div>
    `;

    toggleModal(html);
}

function addWishlistToGroup(groupID, userID){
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
                addWishlistToGroupTwo(result.wishlists, userID, groupID)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists?notAMemberOfGroupID=" + groupID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function addWishlistToGroupTwo(wishlistArray, userID, groupID) {
    var pickerHTML = pickerDatalistsHTML(wishlistArray.map(entry => ({id: entry.id, name: entry.name})));

    var html = '';

    html += `
        <div class="profile-icon clickable top-left-button" ${onClick('showWishlistsInGroup', String(groupID), String(userID))} title="${t("Go back")}" style="">
            <img class="icon-img" src="/assets/arrow-left.svg">
        </div>

        <label for="newMemberID" style="">${t("Add your wishlists to the group:")}</label><br>
        <div class="addNewMemberButtons">
            <input type="text" name="newMemberID" id="newMemberID" list="userList" placeholder="${t("My cool wishlist")}" value="" autocomplete="off" style="margin: 1em 0.5em 1em 1em;" />
            <div class="profile-icon clickable" data-on-click="addWishlistToSelection" title="${t("Add member")}" style="margin: 0 1em 0 0;">
                <img class="icon-img" src="/assets/plus.svg">
            </div>
        </div>

        ${pickerHTML}

        <div id="newMembers" class="newMembers">
        </div>

        <form action="" class="" ${onSubmit('addWishlistToGroupThree', String(groupID), String(userID))}>
            <button id="register-button" type="submit" href="/">${t("Add to group")}</button>
        </form>
    `;

    toggleModal(html);
}

function addWishlistToGroupThree(groupID, userID) {
    var newMembersDivChildren = document.getElementById("newMembers").children
    var selectedWishlists = [];

    for (var i=0; i < newMembersDivChildren.length; i++) {
        var newMemberMail = newMembersDivChildren[i].id.replace("newMember-", "")
        selectedWishlists.push(newMemberMail)
    }

    if(selectedWishlists.length < 1) {
        alert(t("You must provide one or more wishlists."))
        return;
    }

    var form_obj = { 
        "wishlists": selectedWishlists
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
                showWishlistsInGroup(groupID, userID);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/groups/" + groupID + "/add");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function removeWishlistFromGroup(wishlistID, groupID, userID) {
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
                showWishlistsInGroup(groupID, userID);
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

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    editGroup,
    updateGroup,
    groupMembers,
    getUsersForGroupMembers,
    addGroupMembers,
    removeGroupMember,
    leaveGroup,
    deleteGroup,
    createGroup,
    createGroupTwo,
    createGroupFour,
    createGroupSix,
    addWishlistToSelection,
    showWishlistsInGroup,
    addWishlistToGroup,
    addWishlistToGroupThree,
    removeWishlistFromGroup,
});
