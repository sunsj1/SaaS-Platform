package handlers

import (
	"encoding/json"
	"log"
	"net/http"

	"payment-service/models"
)

// SettingsRequest represents the request body for settings
type SettingsRequest struct {
	SellerID       string              `json:"sellerId"`
	BusinessInfo   models.BusinessInfo   `json:"businessInfo"`
	WhatsappConfig models.WhatsappConfig `json:"whatsappConfig"`
	StripeConfig   models.StripeConfig   `json:"stripeConfig"`
}

// GetSettingsHandler retrieves settings for a seller
func GetSettingsHandler(w http.ResponseWriter, r *http.Request) {
	// Get seller ID from query parameter
	sellerID := r.URL.Query().Get("sellerId")
	if sellerID == "" {
		log.Printf("Missing seller ID in request")
		http.Error(w, "Missing seller ID", http.StatusBadRequest)
		return
	}
	
	// Log request
	log.Printf("GET /api/settings - SellerID: %s", sellerID)
	
	// Find settings for the seller
	setting, err := models.FindSettingBySellerID(sellerID)
	if err != nil {
		// If settings don't exist, return an empty object
		if err.Error() == "mongo: no documents in result" {
			log.Printf("No settings found for seller: %s", sellerID)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(Response{
				Success: true,
				Data: models.Setting{
					SellerID: sellerID,
					BusinessInfo: models.BusinessInfo{},
					WhatsappConfig: models.WhatsappConfig{},
					StripeConfig: models.StripeConfig{},
				},
			})
			return
		}
		
		// For other errors, return an error response
		log.Printf("Error retrieving settings: %v", err)
		http.Error(w, "Failed to retrieve settings", http.StatusInternalServerError)
		return
	}
	
	// Log response
	log.Printf("Settings retrieved successfully for seller: %s", sellerID)
	
	// Return settings
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data:    setting,
	})
}

// CreateOrUpdateSettingsHandler creates or updates settings for a seller
func CreateOrUpdateSettingsHandler(w http.ResponseWriter, r *http.Request) {
	// Parse request body
	var req SettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("Invalid request body: %v", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate seller ID
	if req.SellerID == "" {
		log.Printf("Missing seller ID in request")
		http.Error(w, "Missing seller ID", http.StatusBadRequest)
		return
	}
	
	// Log request
	log.Printf("POST /api/settings - SellerID: %s, Request: %+v", req.SellerID, req)
	
	// Create or update settings
	setting := &models.Setting{
		SellerID:       req.SellerID,
		BusinessInfo:   req.BusinessInfo,
		WhatsappConfig: req.WhatsappConfig,
		StripeConfig:   req.StripeConfig,
	}
	
	err := setting.CreateOrUpdateSetting()
	if err != nil {
		log.Printf("Error creating/updating settings: %v", err)
		http.Error(w, "Failed to create/update settings", http.StatusInternalServerError)
		return
	}
	
	// Retrieve the updated settings
	updatedSetting, err := models.FindSettingBySellerID(req.SellerID)
	if err != nil {
		log.Printf("Error retrieving updated settings: %v", err)
		http.Error(w, "Failed to retrieve updated settings", http.StatusInternalServerError)
		return
	}
	
	// Log response
	log.Printf("Settings created/updated successfully for seller: %s", req.SellerID)
	
	// Return updated settings
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{
		Success: true,
		Data:    updatedSetting,
	})
} 