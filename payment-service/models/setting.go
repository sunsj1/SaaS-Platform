package models

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"

	"payment-service/utils"
)

// BusinessInfo represents business information
type BusinessInfo struct {
	BusinessName   string `bson:"business_name" json:"businessName"`
	Category       string `bson:"category" json:"category"`
	WhatsappNumber string `bson:"whatsapp_number" json:"whatsappNumber"`
	PublicLink     string `bson:"public_link" json:"publicLink"`
}

// WhatsappConfig represents WhatsApp configuration
type WhatsappConfig struct {
	APIKey            string `bson:"api_key" json:"apiKey"`
	WebhookURL        string `bson:"webhook_url" json:"webhookUrl"`
	TemplateSyncStatus bool   `bson:"template_sync_status" json:"templateSyncStatus"`
}

// StripeConfig represents Stripe configuration
type StripeConfig struct {
	PublishableKey   string `bson:"publishable_key" json:"publishableKey"`
	WebhookConnected bool   `bson:"webhook_connected" json:"webhookConnected"`
}

// Setting represents a seller's settings
type Setting struct {
	ID            primitive.ObjectID `bson:"_id,omitempty" json:"id,omitempty"`
	SellerID      string             `bson:"seller_id" json:"sellerId"`
	BusinessInfo  BusinessInfo       `bson:"business_info" json:"businessInfo"`
	WhatsappConfig WhatsappConfig    `bson:"whatsapp_config" json:"whatsappConfig"`
	StripeConfig  StripeConfig       `bson:"stripe_config" json:"stripeConfig"`
	CreatedAt     time.Time          `bson:"created_at" json:"createdAt"`
	UpdatedAt     time.Time          `bson:"updated_at" json:"updatedAt"`
}

// GetSettingsCollection returns the settings collection
func GetSettingsCollection() *mongo.Collection {
	return utils.GetCollection("settings")
}

// FindSettingBySellerID finds settings by seller ID
func FindSettingBySellerID(sellerID string) (*Setting, error) {
	var setting Setting
	
	filter := bson.M{"seller_id": sellerID}
	err := GetSettingsCollection().FindOne(context.Background(), filter).Decode(&setting)
	
	return &setting, err
}

// CreateOrUpdateSetting creates or updates settings for a seller
func (s *Setting) CreateOrUpdateSetting() error {
	// Set timestamps
	now := time.Now()
	s.UpdatedAt = now
	
	// Check if settings already exist for this seller
	existingSetting, err := FindSettingBySellerID(s.SellerID)
	if err == nil {
		// Settings exist, update them
		s.ID = existingSetting.ID
		s.CreatedAt = existingSetting.CreatedAt
		
		// Create update document
		update := bson.M{
			"$set": bson.M{
				"business_info":   s.BusinessInfo,
				"whatsapp_config": s.WhatsappConfig,
				"stripe_config":   s.StripeConfig,
				"updated_at":      s.UpdatedAt,
			},
		}
		
		// Execute update
		filter := bson.M{"_id": s.ID}
		_, err = GetSettingsCollection().UpdateOne(context.Background(), filter, update)
		return err
	}
	
	// Settings don't exist, create new document
	s.CreatedAt = now
	
	// Insert document (without upsert option)
	_, err = GetSettingsCollection().InsertOne(context.Background(), s)
	return err
} 