package database

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/models"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/thanhpk/randstr"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

var Instance *gorm.DB
var dbError error

func Connect(dbType string, timezone string, dbUsername string, dbPassword string, dbIP string, dbPort int, dbName string, dbSSL bool, dbLocation string) error {

	if strings.ToLower(dbType) == "postgres" {
		logger.Log.Debug("attempting to connect to postgres database")

		var sslString = "disable"
		if dbSSL {
			sslString = "require"
		}

		connStrDb := "host=" + dbIP + " user=" + dbUsername + " password=" + dbPassword + " dbname=" + dbName + " port=" + strconv.Itoa(dbPort) + " sslmode=" + sslString + " TimeZone=" + timezone
		Instance, dbError = gorm.Open(postgres.New(postgres.Config{
			DSN:                  connStrDb,
			PreferSimpleProtocol: true,
		}), &gorm.Config{
			PrepareStmt: true,
		})
		if dbError != nil {
			logger.Log.Error("failed to connect to database. error: " + dbError.Error())
			return errors.New("failed to connect to database")
		}
	} else if strings.ToLower(dbType) == "sqlite" {
		logger.Log.Debug("attempting to connect to sqlite database")

		_, err := os.Stat(config.ConfigFile.DBLocation)
		if errors.Is(err, fs.ErrNotExist) {
			err = InitializeSQLiteDB()
			if err != nil {
				return errors.New("failed to initialize SQLite file")
			}
		} else if err != nil {
			return errors.New("failed to verify SQLite file")
		}

		dbSQL, err := sql.Open("sqlite", "file:"+config.ConfigFile.DBLocation+"?_pragma=busy_timeout(5000)")
		if err != nil {
			logger.Log.Error("failed to open database. error: " + err.Error())
			return errors.New("failed to open database")
		}

		Instance, dbError = gorm.Open(sqlite.Dialector{Conn: dbSQL}, &gorm.Config{})
		if dbError != nil {
			logger.Log.Error("failed to connect to database. error: " + dbError.Error())
			return errors.New("failed to connect to database")
		}
	} else if strings.ToLower(dbType) == "mysql" {
		logger.Log.Debug("attempting to connect to mysql database")

		connStrDb := dbUsername + ":" + dbPassword + "@tcp(" + dbIP + ":" + strconv.Itoa(dbPort) + ")/" + dbName + "?parseTime=True&loc=" + url.QueryEscape(timezone) + "&charset=utf8mb4"

		// Connect to DB without DB Name
		Instance, dbError = gorm.Open(mysql.Open(connStrDb), &gorm.Config{})
		if dbError != nil {

			if strings.Contains(dbError.Error(), "Unknown database '"+dbName+"'") {
				err := CreateTable(dbUsername, dbPassword, dbIP, dbPort, dbName)
				if err != nil {
					return err
				} else {
					Instance, dbError = gorm.Open(mysql.Open(connStrDb), &gorm.Config{})
					if dbError != nil {
						return dbError
					}
				}
			} else {
				logger.Log.Error("failed to connect to database. error: " + dbError.Error())
				return errors.New("failed to connect to database")
			}
		}
	} else {
		return errors.New("database type not recognized")
	}

	return nil
}

// CreateTable creates the MySQL database when it does not yet exist. It connects
// to the server without selecting a database, so it can issue CREATE DATABASE.
func CreateTable(dbUsername string, dbPassword string, dbIP string, dbPort int, dbName string) error {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/?parseTime=True", dbUsername, dbPassword, dbIP, dbPort)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		logger.Log.Error("failed to open mysql connection to create database. error: " + err.Error())
		return errors.New("failed to open mysql connection to create database")
	}
	defer db.Close()

	// dbName originates from trusted config; wrap in backticks to allow names
	// that would otherwise need quoting.
	_, err = db.Exec("CREATE DATABASE IF NOT EXISTS `" + dbName + "`;")
	if err != nil {
		logger.Log.Error("failed to create mysql database. error: " + err.Error())
		return errors.New("failed to create mysql database")
	}

	return nil
}

func Migrate() {
	errUser := Instance.AutoMigrate(&models.User{})
	errInvite := Instance.AutoMigrate(&models.Invite{})
	errGroup := Instance.AutoMigrate(&models.Group{})
	errGroupMembership := Instance.AutoMigrate(&models.GroupMembership{})
	errWishlist := Instance.AutoMigrate(&models.Wishlist{})
	errWishlistMembership := Instance.AutoMigrate(&models.WishlistMembership{})
	errWishlistCollaborator := Instance.AutoMigrate(&models.WishlistCollaborator{})
	errWishCategory := Instance.AutoMigrate(&models.WishCategory{})
	errWish := Instance.AutoMigrate(&models.Wish{})
	errWishlistWish := Instance.AutoMigrate(&models.WishlistWish{})
	errWishClaim := Instance.AutoMigrate(&models.WishClaim{})
	errWishClaimParticipant := Instance.AutoMigrate(&models.WishClaimParticipant{})
	errNews := Instance.AutoMigrate(&models.News{})
	errMFARecoveryCode := Instance.AutoMigrate(&models.MFARecoveryCode{})
	errSession := Instance.AutoMigrate(&models.Session{})
	errOAuthClient := Instance.AutoMigrate(&models.OAuthClient{})
	errAuthorizationCode := Instance.AutoMigrate(&models.AuthorizationCode{})
	errOAuthConsent := Instance.AutoMigrate(&models.OAuthConsent{})

	err := errors.Join(errUser, errInvite, errGroup, errGroupMembership, errWishlist, errWishlistMembership, errWishlistCollaborator, errWishCategory, errWish, errWishlistWish, errWishClaim, errWishClaimParticipant, errNews, errMFARecoveryCode, errSession, errOAuthClient, errAuthorizationCode, errOAuthConsent)
	if err != nil {
		panic(err)
	}

	// Wishes are read through their placements, so a wish without one would
	// vanish from its list.
	if err := EnsureWishPlacements(); err != nil {
		panic(err)
	}

	// Ensure the built-in first-party web client exists.
	if err := SeedFirstPartyClient(); err != nil {
		panic(err)
	}
	if err := WithdrawWishlistsFromOutsideGroups(); err != nil {
		logger.Log.Error("failed to withdraw wishlists from the groups their owners aren't in. error: " + err.Error())
	}

	// Claims are read through their participants, so a claim nobody is on
	// would vanish from its wish.
	if err := MigrateWishClaims(); err != nil {
		panic(err)
	}

	// Accounts deleted before deleting freed their e-mail address and single
	// sign-on identity still hold them, which keeps those people from
	// registering or signing in again.
	if err := FreeDeletedUserIdentities(); err != nil {
		logger.Log.Error("failed to free the identities of deleted users. error: " + err.Error())
	}

	logger.Log.Debug("database migration completed")
}

// Generate a random invite code an return ut
func GenerateRandomInvite() (string, error) {
	var invite models.Invite

	randomString := randstr.String(16)
	invite.Code = strings.ToUpper(randomString)
	invite.ID = uuid.New()

	record := Instance.Create(&invite)
	if record.Error != nil {
		return "", record.Error
	}

	return invite.Code, nil
}

// NewVerificationCode returns a fresh code for confirming an e-mail address.
// It isn't stored: a caller that saves the user itself sets it on the model,
// so the code changes in the same write as the address it confirms.
func NewVerificationCode() string {
	return strings.ToUpper(randstr.String(8))
}

// Generate a random verification code an return ut
func GenerateRandomVerificationCodeForUser(userID uuid.UUID) (string, error) {

	verificationCode := NewVerificationCode()

	var user models.User
	userRecord := Instance.
		Model(user).
		Where("id = ? AND enabled = ?", userID, true).
		Update("verification_code", verificationCode)

	if userRecord.Error != nil {
		return "", userRecord.Error
	}
	if userRecord.RowsAffected != 1 {
		return "", errors.New("verification code not changed in database")
	}

	return verificationCode, nil

}

// Verify e-mail is not in use. Case is ignored, so "Ada@x.com" and
// "ada@x.com" can't become two accounts.
func VerifyUniqueUserEmail(providedEmail string) (bool, error) {
	var user models.User
	userRecords := Instance.
		Where("enabled = ? AND LOWER(email) = LOWER(?)", true, providedEmail).
		Find(&user)

	if userRecords.Error != nil {
		return false, userRecords.Error
	}
	if userRecords.RowsAffected != 0 {
		return false, nil
	}
	return true, nil
}

// Verify if user has a verification code set
func VerifyUserHasVerificationCode(userID uuid.UUID) (bool, error) {
	var user models.User
	userRecords := Instance.
		Where("id = ? AND enabled = ?", userID, true).
		Find(&user)

	if userRecords.Error != nil {
		return false, userRecords.Error
	}
	if userRecords.RowsAffected != 1 {
		return false, errors.New("couldn't find the user")
	}

	if user.VerificationCode == nil || *user.VerificationCode == "" {
		return false, nil
	} else {
		return true, nil
	}
}

// ConfirmUserVerificationCode marks the user verified if code is their
// current verification code, and clears the code so it can't be used again.
// Checking and setting in one statement leaves no moment where the code has
// been checked but the address it was sent to has since changed.
func ConfirmUserVerificationCode(userID uuid.UUID, code string) (bool, error) {
	record := Instance.
		Model(&models.User{}).
		Where("id = ? AND enabled = ? AND verification_code = ?", userID, true, code).
		Updates(map[string]interface{}{"verified": true, "verification_code": nil})
	if record.Error != nil {
		return false, record.Error
	}
	return record.RowsAffected == 1, nil
}

// Verify if user is verified
func VerifyUserIsVerified(userID uuid.UUID) (bool, error) {
	var user models.User

	userRecords := Instance.
		Where("id = ?", userID).
		Find(&user)

	if userRecords.Error != nil {
		return false, userRecords.Error
	}
	if userRecords.RowsAffected != 1 {
		return false, errors.New("no user found")
	}

	return *user.Verified, nil
}

// Verify unsued invite code exists
func VerifyUnusedUserInviteCode(providedCode string) (bool, error) {
	var inviteStruct models.Invite

	inviteRecords := Instance.
		Where("code = ? AND enabled = ? AND used = ?", providedCode, true, false).
		Find(&inviteStruct)

	if inviteRecords.Error != nil {
		return false, inviteRecords.Error
	}
	if inviteRecords.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Set user to verified
func SetUserVerification(userID uuid.UUID, verified bool) error {
	var user models.User

	userRecords := Instance.
		Model(user).Where("id = ? AND enabled = ?", userID, true).
		Update("verified", verified)

	if userRecords.Error != nil {
		return userRecords.Error
	}
	if userRecords.RowsAffected != 1 {
		return errors.New("verification not changed in database")
	}

	return nil
}

// Set group to disabled
func DeleteGroup(GroupID uuid.UUID) error {
	var group models.Group

	groupRecords := Instance.
		Model(group).Where("id = ?", GroupID).
		Update("enabled", false)

	if groupRecords.Error != nil {
		return groupRecords.Error
	}
	if groupRecords.RowsAffected != 1 {
		return errors.New("failed to delete group in database")
	}
	return nil
}

// DeleteGroupMembership disables a group membership and stops sharing the
// member's wishlists with the group: a wishlist is only shared with groups
// its owner is in, and the member no longer sees the group to withdraw them.
func DeleteGroupMembership(GroupMembershipID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		var groupMembership models.GroupMembership
		if err := tx.Where("id = ?", GroupMembershipID).Take(&groupMembership).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("failed to delete group membership in database")
		} else if err != nil {
			return err
		}

		groupRecords := tx.
			Model(&models.GroupMembership{}).
			Where("id = ?", GroupMembershipID).
			Update("enabled", false)
		if groupRecords.Error != nil {
			return groupRecords.Error
		}
		if groupRecords.RowsAffected != 1 {
			return errors.New("failed to delete group membership in database")
		}

		return tx.Model(&models.WishlistMembership{}).
			Where("group_id = ? AND enabled = ? AND wishlist_id IN (?)", groupMembership.GroupID, true,
				tx.Model(&models.Wishlist{}).Select("id").Where("owner_id = ?", groupMembership.MemberID)).
			Update("enabled", false).Error
	})
}

// WithdrawWishlistsFromOutsideGroups stops sharing each wishlist with the
// groups its owner isn't in: shared by an owner who has since left, or by
// one who never was a member, through a route that didn't check it.
func WithdrawWishlistsFromOutsideGroups() error {
	return Instance.Exec(`UPDATE wishlist_memberships SET enabled = ? WHERE enabled = ? AND NOT EXISTS (
		SELECT 1 FROM wishlists JOIN group_memberships ON group_memberships.member_id = wishlists.owner_id
		WHERE wishlists.id = wishlist_memberships.wishlist_id
		AND group_memberships.group_id = wishlist_memberships.group_id
		AND group_memberships.enabled = ? AND group_memberships.deleted_at IS NULL)`, false, true, true).Error
}

// Set wishlist to disabled
func DeleteWishlist(WishlistID uuid.UUID) error {
	var wishlist models.Wishlist

	wishlistRecords := Instance.
		Model(wishlist).
		Where("id = ?", WishlistID).
		Update("enabled", false)

	if wishlistRecords.Error != nil {
		return wishlistRecords.Error
	}
	if wishlistRecords.RowsAffected != 1 {
		return errors.New("failed to delete wishlist in database")
	}
	return nil
}

// Set wishlist membership to disabled
func DeleteWishlistMembership(WishlistMembershipID uuid.UUID) error {
	var wishlistMembership models.WishlistMembership

	wishlistMembershipRecords := Instance.
		Model(wishlistMembership).
		Where("id = ?", WishlistMembershipID).
		Update("enabled", false)

	if wishlistMembershipRecords.Error != nil {
		return wishlistMembershipRecords.Error
	}
	if wishlistMembershipRecords.RowsAffected != 1 {
		return errors.New("failed to delete wishlist membership in database")
	}
	return nil
}

func InitializeSQLiteDB() error {
	logger.Log.Info("initializing new SQLite file at: " + config.ConfigFile.DBLocation)
	file, err := os.Create(config.ConfigFile.DBLocation)
	if err != nil {
		logger.Log.Error("failed to create DB file. error: " + err.Error())
		return errors.New("failed to create DB file")
	}
	err = file.Close()
	if err != nil {
		logger.Log.Error("failed to close DB file. error: " + err.Error())
		return errors.New("failed to close DB file")
	}
	return nil
}
