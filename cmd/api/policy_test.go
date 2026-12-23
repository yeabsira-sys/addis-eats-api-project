package main

import (
	"testing"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/auth"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/golang-jwt/jwt/v5"
)

func claimsFor(id, role string) *auth.Claims {
	return &auth.Claims{
		Role:             role,
		RegisteredClaims: jwt.RegisteredClaims{Subject: id},
	}
}

func TestPolicyOrderOwnership(t *testing.T) {
	app := &application{}
	o := order.Order{UserID: "u-customer", CourierID: "", Status: order.StatusPlaced}

	customer := claimsFor("u-customer", "customer")
	other := claimsFor("u-other", "customer")
	courier := claimsFor("u-courier", "courier")
	restaurant := claimsFor("u-restaurant", "restaurant")

	if !app.canView(customer, o) {
		t.Error("owner should view own order")
	}
	if app.canView(other, o) {
		t.Error("another customer must not view the order")
	}
	if !app.canModify(customer, o) {
		t.Error("owner should modify pending order")
	}
	if app.canModify(other, o) {
		t.Error("another customer must not modify the order")
	}
	if !app.canView(courier, o) || !app.canModify(courier, o) {
		t.Error("courier should access unassigned order")
	}
	if !app.canView(restaurant, o) {
		t.Error("restaurant has platform-wide read visibility")
	}
	if app.canView(nil, o) || app.canModify(nil, o) {
		t.Error("nil claims must fail closed")
	}
}

func TestCanModifyDishRequiresOwnership(t *testing.T) {
	app := &application{}
	d := menu.Dish{ID: "d1", RestaurantID: "u-9c5d"}

	owner := claimsFor("u-9c5d", "restaurant")
	other := claimsFor("u-other", "restaurant")
	customer := claimsFor("u-9c5d", "customer")

	if !app.canModifyDish(owner, d) {
		t.Error("owning restaurant should modify dish")
	}
	if app.canModifyDish(other, d) {
		t.Error("another restaurant must not modify dish")
	}
	if app.canModifyDish(customer, d) {
		t.Error("customer must not modify dish")
	}
}
