function load_page(result) {

    if(result !== false) {
       
        try {

            var login_data = JSON.parse(result);

            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            admin = login_data.data.admin;
            adminSelfID = login_data.data.id;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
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
            <span class="close clickable" style="padding: 0 0.25em;" data-on-click="toggleModal">&times;</span>
            <div class="modalContent" id="modalContent">
            </div>
            <div id="caption"></div>
        </div>

        <div class="modules" id="admin-page">
            
            <div class="server-info" id="server-info">
                <h3 id="server-info-title">Server info:</h3>
                <div id="server-info-body">
                    <div class="server-info-line"><div class="server-info-title">Loading</div><div class="server-info-value is-muted">…</div></div>
                </div>
            </div>

            <div class="invites" id="invites">
                <h3 id="invitation-module-title">Invites:</h3>
                <div class="invite-list" id="invite-list">
                </div>
                <button type="submit" data-on-click="generate_invite" id="generate_invite_button" style=""><img src="assets/plus.svg" class="btn_logo"><p2>Generate</p2></button>
            
            </div>

            <div class="users-module" id="users-module">
                <h3 id="users-module-title">Users:</h3>
                <div class="user-list" id="user-list">
                </div>
                <div>
                    <input class="clickable" style="margin-top: 0.5em;" type="checkbox" id="users-show-deleted" name="users-show-deleted" value="confirm" data-on-change="place_users">
                    <label for="users-show-deleted" class="clickable">Show deleted users</label>
                </div>
            </div>

            <div class="currency-module" id="currency-module">

                <h3 id="currency-module-title">Currency:</h3>

                <input type="text" name="currency" id="currency" placeholder="What currency can wishes be listed in?" value="" autocomplete="off" required />

                <input class="clickable" style="margin-top: 0.5em;" type="checkbox" id="currency-padding" name="currency-padding" value="confirm" >
                <label for="currency-padding" class="clickable">Pad the currency string</label><br>

                <input class="clickable" style="margin-top: 1em;" type="checkbox" id="currency-left" name="currency-left" value="confirm" >
                <label for="currency-left" class="clickable">Currency on the left side</label><br>

                <button type="submit" data-on-click="update_currency" id="update_currency_button" style=""><img src="assets/check.svg" class="btn_logo"><p2>Update</p2></button>

            </div>

            <div class="security-module" id="security-module">

                <h3 id="security-module-title">Security:</h3>

                <input class="clickable" style="margin-top: 0.5em;" type="checkbox" id="mfa-enforced" name="mfa-enforced" value="confirm" >
                <label for="mfa-enforced" class="clickable">Require all local users to set up two-factor authentication</label><br>

                <input class="clickable" style="margin-top: 1em;" type="checkbox" id="mfa-recovery-codes" name="mfa-recovery-codes" value="confirm" >
                <label for="mfa-recovery-codes" class="clickable">Issue recovery codes when users enroll</label><br>

                <button type="submit" data-on-click="update_server_settings" id="update_security_button" style=""><img src="assets/check.svg" class="btn_logo"><p2>Update</p2></button>

            </div>

            <div class="oauth-clients-module" id="oauth-clients-module">

                <h3 id="oauth-clients-title">Connected apps:</h3>

                <div class="oauth-client-list" id="oauth-client-list"></div>

            </div>

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = 'Ultimate power';
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();

        if(!admin) {
            document.getElementById('content').innerHTML = "...";
            error("You are not an admin.")
        } else {
            get_server_info();
            get_invites();
            get_users();
            get_currency();
            get_oauth_clients();
        }

    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function get_server_info() {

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

                place_server_info(result.server)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/server/info");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

// Escape untrusted config strings before injecting them into the panel.
function escapeServerInfo(value) {
    return String(value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
}

// Build one label + value chip. kind: "text" | "mono" | "bool" | "warn".
function serverInfoRow(label, value, kind) {
    var chip;

    if(kind === "bool") {
        chip = value
            ? '<div class="server-info-value is-on">Enabled</div>'
            : '<div class="server-info-value is-off">Disabled</div>';
    } else {
        var text = (value === null || value === undefined) ? "" : String(value);
        if(text.trim() === "") {
            chip = '<div class="server-info-value is-muted">Not set</div>';
        } else if(kind === "warn") {
            chip = '<div class="server-info-value is-warn">' + escapeServerInfo(text) + '</div>';
        } else if(kind === "mono") {
            chip = '<div class="server-info-value is-mono">' + escapeServerInfo(text) + '</div>';
        } else {
            chip = '<div class="server-info-value">' + escapeServerInfo(text) + '</div>';
        }
    }

    return '<div class="server-info-line"><div class="server-info-title">' + escapeServerInfo(label) + '</div>' + chip + '</div>';
}

// Wrap a set of rows under a small section heading.
function serverInfoGroup(title, rows) {
    return '<div class="server-info-group"><div class="server-info-group-title">' + escapeServerInfo(title) + '</div>' + rows.join("") + '</div>';
}

// "15 minutes", "1 day"; empty for a missing value so the row reads "Not set".
function pluralUnit(count, unit) {
    if(count === null || count === undefined) {
        return "";
    }
    return count + " " + unit + (count === 1 ? "" : "s");
}

function place_server_info(server_info) {
    var groups = [];

    // Application
    var application = [
        serverInfoRow("Name", server_info.app_name, "text"),
        serverInfoRow("Version", server_info.poenskelisten_version, "text"),
        serverInfoRow("Environment", server_info.poenskelisten_environment, "text"),
        (server_info.poenskelisten_external_url || "").trim() === ""
            ? serverInfoRow("External URL", ((server_info.poenskelisten_additional_urls || []).length === 0
                ? "Not set: login only works from "
                : "Not set: links and single sign-on use ") + server_info.oauth_issuer, "warn")
            : serverInfoRow("External URL", server_info.poenskelisten_external_url, "mono"),
        serverInfoRow("Additional URLs", (server_info.poenskelisten_additional_urls || []).join(", "), "mono"),
        serverInfoRow("Trusted proxies", (server_info.poenskelisten_trusted_proxies || []).join(", "), "mono"),
        serverInfoRow("Port", server_info.poenskelisten_port, "text"),
        serverInfoRow("Timezone", server_info.timezone, "text"),
        serverInfoRow("Log level", server_info.poenskelisten_log_level, "text")
    ];
    if((server_info.poenskelisten_environment || "").toLowerCase() === "test") {
        application.push(serverInfoRow("Test email", server_info.poenskelisten_test_email, "mono"));
    }
    groups.push(serverInfoGroup("Application", application));

    // Database
    var database = [ serverInfoRow("Type", server_info.database_type, "text") ];
    if((server_info.database_type || "").toLowerCase() === "sqlite") {
        database.push(serverInfoRow("File", server_info.database_location, "mono"));
    } else {
        database.push(serverInfoRow("Name", server_info.database_name, "text"));
        database.push(serverInfoRow("Host", server_info.database_host, "mono"));
        database.push(serverInfoRow("Port", server_info.database_port, "text"));
        database.push(serverInfoRow("SSL", server_info.database_ssl, "bool"));
    }
    groups.push(serverInfoGroup("Database", database));

    // Email
    var email = [ serverInfoRow("Status", server_info.smtp_enabled, "bool") ];
    if(server_info.smtp_enabled) {
        email.push(serverInfoRow("Host", server_info.smtp_host, "mono"));
        email.push(serverInfoRow("Port", server_info.smtp_port, "text"));
        email.push(serverInfoRow("From", server_info.smtp_from, "mono"));
    }
    groups.push(serverInfoGroup("Email", email));

    // Single sign-on
    var sso = [ serverInfoRow("Status", server_info.oidc_enabled, "bool") ];
    if(server_info.oidc_enabled) {
        sso.push(serverInfoRow("Provider", server_info.oidc_provider_name, "text"));
        sso.push(serverInfoRow("Issuer", server_info.oidc_issuer_url, "mono"));
        sso.push(serverInfoRow("Client ID", server_info.oidc_client_id, "mono"));
        sso.push(serverInfoRow("Redirect URL", server_info.oidc_redirect_url, "mono"));
        sso.push(serverInfoRow("Auto-create users", server_info.oidc_auto_create_users, "bool"));
        sso.push(serverInfoRow("Password login", server_info.local_login_enabled, "bool"));
    }
    groups.push(serverInfoGroup("Single sign-on", sso));

    // Security
    groups.push(serverInfoGroup("Security", [
        serverInfoRow("Require MFA", server_info.mfa_enforced, "bool"),
        serverInfoRow("Recovery codes", server_info.mfa_recovery_codes_enabled, "bool"),
        serverInfoRow("Access token lifetime", pluralUnit(server_info.access_token_minutes, "minute"), "text"),
        serverInfoRow("Login lasts", pluralUnit(server_info.refresh_token_days, "day"), "text")
    ]));

    // AI assistants: registering third-party apps is only possible while MCP is on.
    var mcp = [ serverInfoRow("Status", server_info.mcp_enabled, "bool") ];
    if(server_info.mcp_enabled) {
        mcp.push(serverInfoRow("Endpoint", server_info.mcp_endpoint, "mono"));
    }
    mcp.push(serverInfoRow("App registration", server_info.mcp_enabled, "bool"));
    groups.push(serverInfoGroup("AI assistants (MCP)", mcp));

    document.getElementById("server-info-body").innerHTML = groups.join("");

    // Keep the editable security toggles in sync with the reported state.
    document.getElementById('mfa-enforced').checked = server_info.mfa_enforced === true
    document.getElementById('mfa-recovery-codes').checked = server_info.mfa_recovery_codes_enabled === true
}

function update_server_settings() {

    var mfaEnforced = document.getElementById('mfa-enforced').checked;
    var mfaRecoveryCodes = document.getElementById('mfa-recovery-codes').checked;

    var form_data = JSON.stringify({ "mfa_enforced" : mfaEnforced, "mfa_recovery_codes_enabled" : mfaRecoveryCodes });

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
                success(result.message)
                document.getElementById('mfa-enforced').checked = result.mfa_enforced === true
                document.getElementById('mfa-recovery-codes').checked = result.mfa_recovery_codes_enabled === true
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/server/settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

function get_invites() {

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

                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/invites");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function place_invites(invites_array) {
    var html = ``;
    
    if(invites_array.length == 0) {
        html = `
            <div id="" class="invitation-object">
                <p id="" style="margin: 0.5em; text-align: center;">...</p>
            </div>
        `;
    } else {
        for(var i = 0; i < invites_array.length; i++) {
            html += `
                <div id="" class="invitation-object">
                    <div class="leaderboard-object-code">
                        Code: ` + invites_array[i].invite_code + `
                    </div>
            `;

            if(invites_array[i].invite_used) {
                html += `
                        <div class="leaderboard-object-user clickable" ${onClick('GetUserData', String(invites_array[i].user.id))}>
                            Used by: ` + invites_array[i].user.first_name + ` ` + invites_array[i].user.last_name + `
                        </div>
                    `;
            } else {
                html += `
                        <div class="leaderboard-object-user">
                            Not used
                        </div>
                        <img class="icon-img clickable" ${onClick('delete_invite', String(invites_array[i].id))} src="/assets/trash-2.svg"></img>
                    `;
            }

            html += `</div>`;

        }
        
    }

    document.getElementById("invite-list").innerHTML = html

    return
}

function generate_invite() {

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

                success(result.message)
                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/invites");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function delete_invite(invide_id) {

    if(!confirm("Are you sure you want to delete this invite?")) {
        return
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

                success(result.message)
                place_invites(result.invites)
                
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/invites/" + invide_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function get_currency() {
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
                //console.log(result)
                document.getElementById('currency').value = result.currency;
                document.getElementById('currency-padding').checked = result.padding;
                document.getElementById('currency-left').checked = result.left;
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/currency");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function update_currency() {

    var currency = document.getElementById('currency').value;
    var padding = document.getElementById('currency-padding').checked;
    var left = document.getElementById('currency-left').checked;

    var form_obj = { 
        "poenskelisten_currency" : currency,
        "poenskelisten_currency_pad": padding,
        "poenskelisten_currency_left": left
    };

    var form_data = JSON.stringify(form_obj);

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

                success(result.message)
                document.getElementById('currency').value = result.currency;
                document.getElementById('currency-padding').checked = result.padding;
                document.getElementById('currency-left').checked = result.left;
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/currency/update");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;

}

function get_oauth_clients() {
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
                place_oauth_clients(result.clients);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "admin/oauth/clients");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function place_oauth_clients(clients) {
    var html = "";
    if(!clients || clients.length === 0) {
        html = `<div class="invitation-object"><p style="margin: 0.5em; text-align: center;">...</p></div>`;
    } else {
        for(var i = 0; i < clients.length; i++) {
            var c = clients[i];
            var name = (c.client_name && c.client_name.trim() !== "") ? c.client_name : c.client_id;
            var suffix = c.enabled ? "" : " (revoked)";

            html += `<div class="invitation-object">`;
            html += `<div class="leaderboard-object-code">${escapeServerInfo(name)}${suffix}</div>`;

            if(c.is_first_party) {
                html += `<div class="leaderboard-object-user">Built-in</div>`;
            } else if(c.enabled) {
                html += `<img class="icon-img clickable" ${onClick('revoke_oauth_client', String(escapeServerInfo(c.client_id)))} src="/assets/trash-2.svg" title="Revoke"></img>`;
            } else {
                html += `<div class="leaderboard-object-user">Revoked</div>`;
            }

            html += `</div>`;
        }
    }
    document.getElementById("oauth-client-list").innerHTML = html;
}

function revoke_oauth_client(clientID) {
    if(!confirm("Revoke this app's access? It will need to be authorized again.")) {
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
                success(result.message);
                get_oauth_clients();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/oauth/clients/" + clientID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Every account the admin can manage, including the ones no invite code
// leads to: the first user, OIDC-created users and, when invites aren't
// required, self-registered ones.
var adminUsers = [];

// The signed-in admin, who can't change their own administrator rights.
var adminSelfID = null;

function get_users() {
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
                adminUsers = result.users || [];
                place_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users?includeDisabled=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function userDisplayName(user) {
    return (user.first_name + " " + user.last_name).trim();
}

function place_users() {
    var showDeleted = document.getElementById("users-show-deleted").checked;
    var users = adminUsers.filter(function(user) {
        return showDeleted || user.enabled;
    });
    users.sort(function(a, b) {
        return userDisplayName(a).localeCompare(userDisplayName(b)) || String(a.email).localeCompare(String(b.email));
    });

    var enabledCount = adminUsers.filter(function(user) { return user.enabled; }).length;
    document.getElementById("users-module-title").innerHTML = "Users (" + enabledCount + "):";

    var html = "";
    if(users.length == 0) {
        html = `<div class="invitation-object"><p style="margin: 0.5em; text-align: center;">...</p></div>`;
    }
    for(var i = 0; i < users.length; i++) {
        var user = users[i];
        var tags = [];
        if(!user.enabled) {
            tags.push("Deleted");
        }
        if(user.admin) {
            tags.push("Admin");
        }
        if(user.mfa_enabled) {
            tags.push("Two-factor");
        }
        if(user.auth_source == "oidc") {
            tags.push("Single sign-on");
        }

        // A deleted account can't be fetched or acted on any more.
        var open = user.enabled ? `class="invitation-object clickable" ${onClick('GetUserData', String(user.id))}` : `class="invitation-object user-deleted"`;
        html += `
            <div ${open}>
                <div class="leaderboard-object-code">${escapeHTML(userDisplayName(user))}</div>
                <div class="leaderboard-object-user">${escapeHTML(user.email || "")}</div>
        `;
        if(tags.length > 0) {
            html += `<div class="leaderboard-object-user user-tags">${escapeHTML(tags.join(" · "))}</div>`;
        }
        html += `</div>`;
    }

    document.getElementById("user-list").innerHTML = html;
}

function GetUserData(userID) {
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
                PlaceUserDataInModal(result.user)
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;
}

function PlaceUserDataInModal(user_object) {
    displayName = "Name:  " + escapeHTML(user_object.first_name + " " + user_object.last_name)
    email = "Email: " + escapeHTML(user_object.email)

    // parse date object
    try {
        var date = new Date(Date.parse(user_object.created_at));
        var date_string = GetDateString(date)
    } catch(e) {
        var date_string = "Error"
        console.log("Join date error: " + e)
    }

    joinedDate = "Joined: " + date_string

    if(user_object.admin) {
        var admin_string = "Yes"
    } else {
        var admin_string = "No"
    }

    adminString = "Administrator: " + admin_string

    if(user_object.mfa_enabled) {
        var mfa_string = "Two-factor: Enabled"
    } else {
        var mfa_string = "Two-factor: Disabled"
    }

    // Not offered on your own account: the server refuses it, so nobody
    // removes the last admin by mistake.
    var adminButton = ""
    if(user_object.id != adminSelfID) {
        if(user_object.admin) {
            adminButton = `<button id="admin-rights-button" ${onClick('adminSetUserAdmin', String(user_object.id), false)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">Remove administrator rights</button>`
        } else {
            adminButton = `<button id="admin-rights-button" ${onClick('adminSetUserAdmin', String(user_object.id), true)} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">Make administrator</button>`
        }
    }

    var mfaButton = ""
    if(user_object.mfa_enabled) {
        mfaButton = `<button id="delete-mfa-button" ${onClick('adminDeleteUserMFA', String(user_object.id))} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">Delete two-factor authentication</button>`
    }

    html = `
        <div class="user-wrapper">
            <div class="profile-icon icon-border icon-background" id="wishlist_owner_image_${user_object.id}" style="width: 5em; height: 5em;">
                <img class="icon-img " src="/assets/user.svg" id="wishlist_owner_image_img_${user_object.id}">
            </div>
            <div class="user-infolist">
                ${displayName}<br>
                ${email}<br>
                ${joinedDate}<br>
                ${adminString}<br>
                ${mfa_string}<br>
            </div>
        </div>

        <div id="user-input" class="user-input" style="width: 100%;">
            <button id="register-button" ${onClick('deleteUser', String(user_object.id))} type="" href="/">Delete user</button>
            ${mfaButton}
            <button id="revoke-sessions-button" ${onClick('adminRevokeUserSessions', String(user_object.id))} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">Sign out everywhere</button>
            ${adminButton}
            <button id="password-reset-button" ${onClick('adminIssuePasswordReset', String(user_object.id))} type="button" style="margin-top: 0.5em; padding: 0.75em 1em;">Create a password reset link</button>
            <div id="password-reset-result" class="password-reset-result"></div>
        </div>
    `;

    toggleModal(html);
    GetProfileImage(user_object.id, `wishlist_owner_image_${user_object.id}`)
}

function GetProfileImage(userID, divID) {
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
                if(!result.default) {
                    PlaceProfileImage(result.image, divID)
                } 
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID + "/image?thumbnail=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function PlaceProfileImage(imageBase64, divID) {
    var image = document.getElementById(divID)
    image.style.backgroundSize = "cover"
    image.innerHTML = ""
    image.style.backgroundImage = `url('${imageBase64}')`
    image.style.backgroundPosition = "center center"
}

function adminDeleteUserMFA(userID) {
    if(!confirm("Remove two-factor authentication for this user? They will be able to log in with just their password.")) {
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
                success(result.message);
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID + "/mfa");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function adminRevokeUserSessions(userID) {
    if(!confirm("Sign this user out of all their sessions? They will need to log in again everywhere.")) {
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
                success(result.message);
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID + "/sessions");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function adminSetUserAdmin(userID, makeAdmin) {
    var question = makeAdmin
        ? "Make this user an administrator? They will get full control of this instance."
        : "Remove this user's administrator rights? They will be signed out everywhere.";
    if(!confirm(question)) {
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
                success(result.message);
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/users/" + userID + "/admin");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({admin: makeAdmin}));
    return;
}

// Shows the link in the window, for the admin to pass on: the user may have
// no working e-mail, or the instance no SMTP.
function adminIssuePasswordReset(userID) {
    if(!confirm("Create a password reset link for this user? Their current password keeps working until the link is used.")) {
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
                var note = "Give this link to the user. It works once, for 24 hours.";
                if(result.emailed) {
                    note += " It was also sent to them by e-mail.";
                }
                document.getElementById("password-reset-result").innerHTML = `
                    <p>${escapeHTML(note)}</p>
                    <input type="text" id="password-reset-link" readonly value="${escapeHTML(result.link)}" data-on-click="selectPasswordResetLink">
                `;
                selectPasswordResetLink();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "admin/users/" + userID + "/password/reset");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

function selectPasswordResetLink() {
    var input = document.getElementById("password-reset-link");
    input.focus();
    input.select();
}

function deleteUser(userID) {
    if(!confirm("Are you sure you want to delete this user?")) {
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
                get_invites();
                get_users();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "admin/users/" + userID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    update_server_settings,
    generate_invite,
    delete_invite,
    update_currency,
    revoke_oauth_client,
    GetUserData,
    place_users,
    adminDeleteUserMFA,
    adminRevokeUserSessions,
    adminSetUserAdmin,
    adminIssuePasswordReset,
    selectPasswordResetLink,
    deleteUser,
});
