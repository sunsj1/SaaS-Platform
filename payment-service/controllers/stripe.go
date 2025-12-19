package controllers

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"time"

	"github.com/stripe/stripe-go/v76"
	"github.com/stripe/stripe-go/v76/checkout/session"
	"github.com/stripe/stripe-go/v76/webhook"

	"payment-service/models"
)

// Initialize Stripe with API key
func InitStripe() {
	stripe.Key = os.Getenv("STRIPE_SECRET_KEY")
}

// CreateCheckoutSession creates a new Stripe checkout session
func CreateCheckoutSession(userID, planID string, amount int64, successURL, cancelURL string) (*stripe.CheckoutSession, error) {
	params := &stripe.CheckoutSessionParams{
		PaymentMethodTypes: stripe.StringSlice([]string{
			"card",
		}),
		LineItems: []*stripe.CheckoutSessionLineItemParams{
			{
				PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
					Currency: stripe.String("usd"),
					ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
						Name: stripe.String("Subscription Plan"),
					},
					UnitAmount: stripe.Int64(amount),
				},
				Quantity: stripe.Int64(1),
			},
		},
		Mode:        stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:  stripe.String(successURL),
		CancelURL:   stripe.String(cancelURL),
		Metadata: map[string]string{
			"user_id": userID,
			"plan_id": planID,
		},
		PaymentIntentData: &stripe.CheckoutSessionPaymentIntentDataParams{
			Metadata: map[string]string{
				"user_id": userID,
				"plan_id": planID,
			},
		},
	}

	session, err := session.New(params)
	if err != nil {
		return nil, err
	}

	return session, nil
}

// HandleStripeWebhook processes Stripe webhook events
func HandleStripeWebhook(payload []byte, signature string) error {
	webhookSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	
	// Add debug logging
	log.Printf("Received webhook with signature: %s", signature)
	
	// Use ConstructEventWithOptions to ignore API version mismatch
	event, err := webhook.ConstructEventWithOptions(
		payload, 
		signature, 
		webhookSecret,
		webhook.ConstructEventOptions{
			IgnoreAPIVersionMismatch: true,
		},
	)
	
	if err != nil {
		log.Printf("Error constructing webhook event: %v", err)
		return err
	}
	
	log.Printf("Processing webhook event type: %s", event.Type)
	
	switch event.Type {
	case "checkout.session.completed":
		var session stripe.CheckoutSession
		err := json.Unmarshal(event.Data.Raw, &session)
		if err != nil {
			log.Printf("Error unmarshaling checkout session: %v", err)
			return err
		}
		
		log.Printf("Checkout session completed: %s", session.ID)
		
		// Extract metadata
		userID, ok := session.Metadata["user_id"]
		if !ok {
			log.Printf("Missing user_id in session metadata")
			return errors.New("missing user_id in session metadata")
		}
		
		planID, ok := session.Metadata["plan_id"]
		if !ok {
			log.Printf("Missing plan_id in session metadata")
			return errors.New("missing plan_id in session metadata")
		}
		
		// Extract payment intent ID
		var paymentIntentID string
		if session.PaymentIntent != nil {
			paymentIntentID = session.PaymentIntent.ID
		} else {
			// If PaymentIntent is nil, we can't proceed
			log.Printf("No payment intent in session")
			return errors.New("no payment intent in session")
		}
		
		// IMPORTANT: First check if a payment with this payment intent ID already exists
		// This is to prevent duplicate records from webhook events
		existingPaymentByIntent, err := models.FindPaymentByStripeID(paymentIntentID)
		if err == nil {
			// Payment already exists with the payment intent ID
			// Just update it with any additional information
			existingPaymentByIntent.UserID = userID
			existingPaymentByIntent.PlanID = planID
			existingPaymentByIntent.Amount = float64(session.AmountTotal) / 100
			
			// Add checkout session ID to metadata
			if existingPaymentByIntent.Metadata == nil {
				existingPaymentByIntent.Metadata = make(map[string]string)
			}
			existingPaymentByIntent.Metadata["checkout_session_id"] = session.ID
			
			err = existingPaymentByIntent.Update()
			if err != nil {
				log.Printf("Error updating existing payment record: %v", err)
				return err
			}
			
			log.Printf("Updated existing payment record with checkout session ID: %s", session.ID)
			return nil
		}
		
		// Next, check if a payment with the checkout session ID already exists
		existingPaymentBySession, err := models.FindPaymentByStripeID(session.ID)
		if err == nil {
			// Payment exists with the session ID, update it with the payment intent ID
			existingPaymentBySession.StripePaymentID = paymentIntentID // Update to use payment intent ID
			
			// Add checkout session ID to metadata
			if existingPaymentBySession.Metadata == nil {
				existingPaymentBySession.Metadata = make(map[string]string)
			}
			existingPaymentBySession.Metadata["checkout_session_id"] = session.ID
			
			err = existingPaymentBySession.Update()
			if err != nil {
				log.Printf("Error updating existing payment record: %v", err)
				return err
			}
			
			log.Printf("Updated payment record from session ID to payment intent ID: %s -> %s", 
				session.ID, paymentIntentID)
			return nil
		}
		
		// Only create a new payment if no existing payment is found
		payment := &models.Payment{
			UserID:          userID,
			PlanID:          planID,
			Amount:          float64(session.AmountTotal) / 100,
			Status:          "pending",
			StripePaymentID: paymentIntentID, // Use payment intent ID, not session ID
			PaymentMethod:   "card",
			PaidAt:          time.Now(),
			Metadata: map[string]string{
				"checkout_session_id": session.ID,
			},
		}
		
		_, err = payment.Create()
		if err != nil {
			log.Printf("Error creating payment record: %v", err)
			return err
		}
		
		log.Printf("Created payment record for session %s with payment intent ID %s", 
			session.ID, paymentIntentID)

	case "payment_intent.succeeded":
		var paymentIntent stripe.PaymentIntent
		err := json.Unmarshal(event.Data.Raw, &paymentIntent)
		if err != nil {
			log.Printf("Error unmarshaling payment intent: %v", err)
			return err
		}
		
		log.Printf("Payment intent succeeded: %s", paymentIntent.ID)
		
		// Try to find by payment intent ID first
		payment, err := models.FindPaymentByStripeID(paymentIntent.ID)
		if err != nil {
			// If not found by payment intent ID, try to find by checkout session ID in metadata
			var checkoutSessionID string
			if paymentIntent.Metadata != nil && paymentIntent.Metadata["checkout_session_id"] != "" {
				checkoutSessionID = paymentIntent.Metadata["checkout_session_id"]
			}
			
			// If we don't have the checkout session ID in metadata, try to find any pending payment
			// with the same payment intent ID
			if checkoutSessionID == "" {
				// Try to find by user_id and plan_id
				if paymentIntent.Metadata != nil {
					userID, hasUserID := paymentIntent.Metadata["user_id"]
					planID, hasPlanID := paymentIntent.Metadata["plan_id"]
					
					if hasUserID && hasPlanID {
						pendingPayment, err := models.FindLatestPendingPaymentByUserAndPlan(userID, planID)
						if err == nil {
							// Update this payment instead of creating a new one
							pendingPayment.Status = "succeeded"
							pendingPayment.PaidAt = time.Unix(paymentIntent.Created, 0)
							
							err = pendingPayment.Update()
							if err != nil {
								log.Printf("Error updating payment record: %v", err)
								return err
							}
							
							log.Printf("Updated pending payment to succeeded for user %s and plan %s", userID, planID)
							return nil
						}
					}
				}
			}
			
			// If we still can't find a matching payment, create a new one as a last resort
			// (existing code for creating a new payment)
			log.Printf("Payment not found for PaymentIntent ID: %s, creating new record", paymentIntent.ID)
			
			// Extract customer ID if available
			var userID string
			if paymentIntent.Customer != nil {
				userID = paymentIntent.Customer.ID
			} else {
				userID = "unknown"
			}
			
			// Create a new payment record
			payment = &models.Payment{
				UserID:          userID,
				PlanID:          "unknown", // We don't have this info from the payment intent
				Amount:          float64(paymentIntent.Amount) / 100,
				Status:          "succeeded",
				StripePaymentID: paymentIntent.ID,
				PaymentMethod:   string(paymentIntent.PaymentMethodTypes[0]),
				PaidAt:          time.Unix(paymentIntent.Created, 0),
			}
			
			_, err = payment.Create()
			if err != nil {
				log.Printf("Error creating payment record: %v", err)
				return err
			}
			
			log.Printf("Created new payment record for payment intent %s", paymentIntent.ID)
			return nil
		}
		
		// Update existing payment record
		payment.Status = "succeeded"
		payment.PaidAt = time.Unix(paymentIntent.Created, 0)
		
		err = payment.Update()
		if err != nil {
			log.Printf("Error updating payment record: %v", err)
			return err
		}
		
		log.Printf("Updated payment record for payment intent %s", paymentIntent.ID)

	case "charge.refunded":
		var charge stripe.Charge
		err := json.Unmarshal(event.Data.Raw, &charge)
		if err != nil {
			log.Printf("Error unmarshaling charge: %v", err)
			return err
		}
		
		log.Printf("Charge refunded: %s", charge.ID)
		
		// Check if payment intent exists
		if charge.PaymentIntent == nil {
			log.Printf("No payment intent in charge")
			return errors.New("no payment intent in charge")
		}
		
		// Find and update payment record
		payment, err := models.FindPaymentByStripeID(charge.PaymentIntent.ID)
		if err != nil {
			log.Printf("Payment not found for PaymentIntent ID: %s", charge.PaymentIntent.ID)
			return nil // Don't return error to avoid webhook retries
		}
		
		payment.Status = "refunded"
		
		err = payment.Update()
		if err != nil {
			log.Printf("Error updating payment record: %v", err)
			return err
		}
		
		log.Printf("Updated payment record for charge %s", charge.ID)
	}

	return nil
} 